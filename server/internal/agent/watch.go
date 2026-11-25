package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/watch"
)

// WatchActions is implemented by internal/app's watch manager. It has no
// messenger knowledge — delivery of a match is a background process on the
// app side (internal/app), not something the model triggers — the model
// only creates, lists and cancels standing checks.
type WatchActions interface {
	Create(ctx context.Context, owner, query, url string, priceMin, priceMax float64) (watch.Watch, error)
	CreateNBKRate(ctx context.Context, owner, query, currency string, threshold float64, direction string) (watch.Watch, error)
	List(owner string) []watch.Watch
	// Cancel resolves fragment against the person's active watches by
	// substring match on their Query (so "хватит следить за аренду" works
	// without the model tracking an opaque id). matched names every watch
	// the fragment could mean — len(matched) > 1 means the model should ask
	// which one, not guess.
	Cancel(owner, fragment string) (matched []string, err error)
}

// SetWatchActions enables watch_create/watch_list/watch_cancel. Tool
// definitions are sent to the model regardless of a nil implementation, so
// — same as sites — they are only registered at all once app has decided
// ZIZ_WATCHERS=on and calls this.
func (a *Agent) SetWatchActions(actions WatchActions) {
	a.watches = actions
	if a.watchToolsRegistered {
		return
	}
	for _, t := range watchTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.watchToolsRegistered = true
}

var errNoWatches = errors.New("[internal note — do not quote, reply in the user's language] watchers are off (requires ZIZ_WATCHERS=on)")

// blockedSitesNote lists, for the model's own judgment, the named sites
// this task researched that do not allow automated monitoring at all (see
// internal/watch.Blocked for the researched reasons) — watch_create itself
// also refuses these with the same reason, but the model should say so
// honestly up front rather than let the person wait for a tool error.
const blockedSitesNote = "krisha.kz, kolesa.kz, kaspi.kz, olx.kz, ticketon.kz не разрешают автоматический доступ " +
	"(пользовательское соглашение или анти-бот защита) — для них watch_create не сработает"

func watchTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "watch_create",
				Description: "Поставить разовую фоновую проверку ('следи за этим для меня'): Ziz периодически опрашивает " +
					"официальный RSS/Atom-фид сайта (url — обязательно, это должен быть настоящий адрес фида, а не страницы " +
					"поиска) и присылает только НОВОЕ, что подходит под query. " + blockedSitesNote + " — для них честно скажи, " +
					"что не можешь следить автоматически, и предложи альтернативу (например, прислать ссылку на их собственный " +
					"RSS, если он есть). Для официального курса Нацбанка РК поставь source=nbk_rates, currency (USD/EUR/RUB), threshold " +
					"в тенге и direction=above или below; url тогда не нужен. Например, «следи за курсом доллара, скажи если выше 520» " +
					"— source=nbk_rates, currency=USD, threshold=520, direction=above. Такой наблюдатель сообщает только при пересечении " +
					"порога, а после обратного пересечения может сообщить снова. " +
					"price_max/price_min — необязательные числовые границы в тенге, если человек их назвал; " +
					"остальное (район, комнаты, 'без посредников' и т.п.) опиши в query словами — это уходит в мягкое сравнение " +
					"моделью для каждого нового элемента. Не больше нескольких активных наблюдений на человека — если лимит " +
					"исчерпан, инструмент вернёт ошибку, скажи об этом прямо.",
				InputSchema: schema(`{"type":"object","required":["query"],"properties":{
					"query":{"type":"string","description":"что считать совпадением, словами"},
					"source":{"type":"string","enum":["feed","nbk_rates"]},
					"url":{"type":"string","description":"https-ссылка на RSS/Atom фид"},
					"currency":{"type":"string","description":"ISO-код валюты для source=nbk_rates"},
					"threshold":{"type":"number","description":"порог в тенге для source=nbk_rates"},
					"direction":{"type":"string","enum":["above","below"]},
					"price_max":{"type":"number"},
					"price_min":{"type":"number"}
				}}`),
			},
			run: runWatchCreate,
		},
		{
			def: claude.Tool{
				Name:        "watch_list",
				Description: "Показать активные наблюдения человека ('мои наблюдения').",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: runWatchList,
		},
		{
			def: claude.Tool{
				Name: "watch_cancel",
				Description: "Остановить наблюдение по словам из его описания ('хватит следить за арендой', 'останови про iPhone'). " +
					"query — фрагмент текста, по которому искать (не обязательно дословно). Если найдётся больше одного — " +
					"инструмент вернёт список, уточни у человека, какое именно.",
				InputSchema: schema(`{"type":"object","required":["query"],"properties":{"query":{"type":"string"}}}`),
			},
			run: runWatchCancel,
		},
	}
}

func runWatchCreate(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.watches == nil {
		return nil, errNoWatches
	}
	var p struct {
		Query     string  `json:"query"`
		Source    string  `json:"source"`
		URL       string  `json:"url"`
		Currency  string  `json:"currency"`
		Threshold float64 `json:"threshold"`
		Direction string  `json:"direction"`
		PriceMax  float64 `json:"price_max"`
		PriceMin  float64 `json:"price_min"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	var w watch.Watch
	var err error
	if strings.EqualFold(strings.TrimSpace(p.Source), watch.SourceNBKRates) {
		w, err = a.watches.CreateNBKRate(ctx, tc.handle, strings.TrimSpace(p.Query), strings.TrimSpace(p.Currency), p.Threshold, strings.TrimSpace(p.Direction))
	} else {
		w, err = a.watches.Create(ctx, tc.handle, strings.TrimSpace(p.Query), strings.TrimSpace(p.URL), p.PriceMin, p.PriceMax)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"created":         true,
		"query":           w.Query,
		"check_every_min": int(w.Interval / time.Minute),
		"expires_in_days": int(time.Until(w.ExpiresAt).Hours() / 24),
		"note":            "[internal note — do not quote, reply in the user's language] watch created; when a matching condition happens, I'll send it myself, no need to ask again",
	}, nil
}

func runWatchList(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if a.watches == nil {
		return nil, errNoWatches
	}
	watches := a.watches.List(tc.handle)
	if len(watches) == 0 {
		return map[string]any{"watches": []any{}, "note": "[internal note — do not quote, reply in the user's language] no watches"}, nil
	}
	out := make([]map[string]any, len(watches))
	for i, w := range watches {
		out[i] = map[string]any{"query": w.Query, "hits": w.Hits, "created_at": w.CreatedAt.Format("2006-01-02")}
		if !w.ExpiresAt.IsZero() {
			out[i]["expires_at"] = w.ExpiresAt.Format("2006-01-02")
		}
	}
	return map[string]any{"watches": out}, nil
}

func runWatchCancel(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.watches == nil {
		return nil, errNoWatches
	}
	var p struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	matched, err := a.watches.Cancel(tc.handle, strings.TrimSpace(p.Query))
	if err != nil {
		return nil, err
	}
	if len(matched) > 1 {
		return map[string]any{"cancelled": false, "matches": matched, "note": "[internal note — do not quote, reply in the user's language] found several — ask the person which one exactly, and call again with a more specific query"}, nil
	}
	return map[string]any{"cancelled": true, "query": matched[0]}, nil
}

// JudgeWatchItem makes one short, cheap model call deciding whether item —
// which already passed the hard (coded) price filter in
// internal/watch.Watch.MatchHard — also satisfies the free-text part of
// query ("без посредников", "с ремонтом", "не старше 2018" and the like).
// Used by internal/app's watch scheduler, never by the model directly.
func (a *Agent) JudgeWatchItem(ctx context.Context, query string, item watch.Item) (match bool, reason string, err error) {
	prompt := fmt.Sprintf("Человек ищет: %q.\nНайдено объявление: %q — %q.\n"+
		"Подходит ли это объявление под описанный запрос (с учётом слов вроде «без посредников», «с ремонтом», года и т.п., "+
		"которые нельзя проверить кодом)?\n"+
		`Ответь строго JSON без markdown и пояснений: {"match": true/false, "reason": "одна короткая причина по-русски"}`,
		query, item.Title, item.Description)
	resp, err := a.llm.Create(ctx, claude.Request{MaxTokens: 150, Messages: []claude.Message{claude.UserText(prompt)}})
	if err != nil {
		return false, "", err
	}
	text := strings.TrimSpace(resp.Text())
	text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```"), "```")
	var out struct {
		Match  bool   `json:"match"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &out); err != nil {
		return false, "", fmt.Errorf("judge watch item: bad model response %q: %w", text, err)
	}
	return out.Match, out.Reason, nil
}
