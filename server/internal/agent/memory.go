package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/usage"
)

func memoryTools() []tool {
	return []tool{{
		def: claude.Tool{
			Name:        "memory_search",
			Description: "Ищет в личных прошлых разговорах человека. Вызывай, когда он спрашивает, что раньше говорил, о чём договорились, адрес/деталь прежней брони или просит напомнить прошлый разговор. Возвращает только 3–5 фрагментов с датой и каналом; в ответе назови дату источника, не придумывай деталей.",
			InputSchema: schema(`{"type":"object","required":["query"],"properties":{"query":{"type":"string","description":"что искать в прошлых разговорах"},"since":{"type":"string","description":"не раньше YYYY-MM-DD или RFC3339; необязательно"}}}`),
		},
		run: runMemorySearch,
	}}
}

func runMemorySearch(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.memory == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] long-term memory is off")
	}
	var p struct {
		Query string `json:"query"`
		Since string `json:"since"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	since, err := parseMemorySince(p.Since, a.loc)
	if err != nil {
		return nil, err
	}
	searchCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	results, err := a.memory.Search(searchCtx, tc.handle, p.Query, since, 5)
	if err != nil {
		return nil, err
	}
	type match struct {
		Date    string `json:"date"`
		Channel string `json:"channel"`
		Text    string `json:"text"`
	}
	out := make([]match, 0, len(results))
	for _, r := range results {
		out = append(out, match{Date: r.At.In(a.loc).Format(time.DateOnly), Channel: r.Channel, Text: r.Text})
	}
	return map[string]any{"matches": out}, nil
}

func parseMemorySince(raw string, loc *time.Location) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.DateOnly, raw); err == nil {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc), nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, errors.New("[internal note — do not quote, reply in the user's language] since must be YYYY-MM-DD or RFC3339")
	}
	return t, nil
}

func (a *Agent) rememberFact(handle, fact, source string, at time.Time) error {
	if a.memory != nil {
		// Do not duplicate a newly remembered personal fact into the legacy,
		// plaintext state.json. Existing facts stay readable for compatibility;
		// facts created with long memory on live only in encrypted memory.json.
		return a.memory.Remember(handle, fact, source, at)
	}
	return a.store.Remember(handle, fact)
}

func (a *Agent) forgetFact(handle, fact string) (bool, error) {
	legacy, err := a.store.Forget(handle, fact)
	if err != nil {
		return false, err
	}
	if a.memory == nil {
		return legacy, nil
	}
	long, err := a.memory.Forget(handle, fact)
	return legacy || long, err
}

func (a *Agent) indexMemory(ctx context.Context, handle string, records ...memory.Record) {
	if a.memory == nil {
		return
	}
	generation := a.memory.BeginIndex(handle)
	ctx = usage.With(ctx, handle, usage.FeatureMemory)
	// Ollama may take seconds on botest. Indexing must never keep the reply in
	// the dispatcher; Store.Index first retains keyword-searchable text and
	// quietly leaves a vector pending when the embedder is down.
	a.memoryIndexWG.Add(1)
	go func() {
		defer a.memoryIndexWG.Done()
		if err := a.memory.IndexIfCurrent(ctx, handle, memoryChannel(handle), generation, records...); err != nil {
			// Never include a user's text in logs. Embedding failure itself is
			// intentionally silent; this only reaches an encrypted disk failure.
			a.log.Warn("memory: index", "handle", handle, "err", err)
		}
	}()
}

// BackfillMemory retries pending embeddings. App runs it in the background;
// errors (usually a temporarily unavailable Ollama) are intentionally quiet.
func (a *Agent) BackfillMemory(ctx context.Context) {
	if a.memory != nil {
		_ = a.memory.Backfill(ctx)
	}
}

func (a *Agent) memoryContext(ctx context.Context, handle, text string) string {
	if a.memory == nil {
		return ""
	}
	var b strings.Builder
	if facts := a.memory.Facts(handle); len(facts) > 0 {
		b.WriteString("Долгая личная память (используй только если относится к запросу):\n")
		for _, fact := range facts {
			fmt.Fprintf(&b, "- %s — записано %s\n", fact.Text, fact.At.In(a.loc).Format(time.DateOnly))
		}
	}
	if !shouldSearchMemory(text) {
		return strings.TrimSpace(b.String())
	}
	searchCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	results, err := a.memory.Search(searchCtx, handle, text, time.Time{}, 5)
	if err != nil {
		a.log.Warn("memory: automatic search", "handle", handle, "err", err)
		return strings.TrimSpace(b.String())
	}
	if len(results) == 0 {
		return strings.TrimSpace(b.String())
	}
	b.WriteString("Подходящие фрагменты прошлых личных разговоров. Если опираешься на них, укажи дату источника; не выдавай догадку за факт:\n")
	for _, r := range results {
		fmt.Fprintf(&b, "- %s (%s): %s\n", r.At.In(a.loc).Format(time.DateOnly), r.Channel, r.Text)
	}
	return strings.TrimSpace(b.String())
}

func memoryChannel(handle string) string {
	switch {
	case strings.HasPrefix(handle, "tg:"):
		return "telegram"
	case strings.HasPrefix(handle, "wa:"):
		return "whatsapp"
	case strings.HasPrefix(handle, "im:") || strings.HasPrefix(handle, "img:"):
		return "imessage"
	case handle == "console":
		return "chat"
	default:
		// iMessage handles are phone numbers or email addresses, not a prefixed
		// transport handle like Telegram and WhatsApp.
		return "imessage"
	}
}

func shouldSearchMemory(text string) bool {
	text = strings.ToLower(text)
	for _, marker := range []string{
		"помнишь", "я говорил", "я говорила", "мы говорили", "мы обсуждали", "мы договорились",
		"о чём договор", "раньше", "прошл", "в октябр", "тот ресторан", "какой адрес", "напомни, о чём",
		"remember", "we discussed", "i told you", "last time",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func forgetAllCommand(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return text == "забудь всё" || text == "забудь все" || text == "забудь всё обо мне" || text == "удали всю память" || text == "удали всё из памяти" || text == "forget everything" || text == "forget all"
}

func forgetThisCommand(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return text == "забудь это" || text == "удали это из памяти" || text == "forget this"
}

func isForgetRequest(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "забуд") ||
		(strings.Contains(text, "удали") && strings.Contains(text, "памят")) ||
		strings.Contains(text, "forget")
}
