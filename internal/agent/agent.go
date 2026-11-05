// Package agent is Ziz's brain: it turns an incoming message into replies,
// calling tools (kino.kz, memory, reminders) in a loop until Claude is done.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/store"
)

const (
	maxSteps       = 8    // tool-use rounds per incoming message
	maxTokens      = 1024 // per model call
	historyForLLM  = 24   // past messages sent to the model
	maxToolPayload = 12_000
)

type LLM interface {
	Create(ctx context.Context, req claude.Request) (*claude.Response, error)
}

type Agent struct {
	llm         LLM
	kino        *kino.Client
	store       *store.Store
	loc         *time.Location
	defaultCity int
	log         *slog.Logger
	now         func() time.Time
	toolIndex   map[string]tool
	toolDefs    []claude.Tool
}

func New(llm LLM, k *kino.Client, st *store.Store, loc *time.Location, defaultCity int, log *slog.Logger) *Agent {
	a := &Agent{llm: llm, kino: k, store: st, loc: loc, defaultCity: defaultCity, log: log, now: time.Now}
	a.toolIndex = map[string]tool{}
	for _, t := range a.tools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	return a
}

// Handle processes one message from `handle` and returns the replies to send
// (Ziz may answer with several short bubbles).
func (a *Agent) Handle(ctx context.Context, handle, text string) ([]string, error) {
	now := a.now().In(a.loc)

	if cmd := strings.ToLower(strings.TrimSpace(text)); cmd == "/reset" || cmd == "/сброс" {
		if err := a.store.ResetHistory(handle); err != nil {
			return nil, err
		}
		return []string{"Окей, начали с чистого листа 🙂"}, nil
	}

	u := a.store.User(handle, a.defaultCity)
	tc := toolCtx{handle: handle, city: cityOr(u.City, a.defaultCity), now: now}

	msgs := historyMessages(u.History)
	msgs = append(msgs, claude.UserText(text))

	system := []claude.Block{{
		Type: "text", Text: systemPrompt(u, now, cityName(tc.city)),
		CacheControl: &claude.CacheControl{Type: "ephemeral"},
	}}

	var reply string
	for step := 0; ; step++ {
		if step == maxSteps {
			reply = "Что-то я закопался 😅 Давай попробуем ещё раз чуть проще?"
			break
		}
		resp, err := a.llm.Create(ctx, claude.Request{MaxTokens: maxTokens, System: system, Messages: msgs, Tools: a.toolDefs})
		if err != nil {
			return nil, err
		}
		a.log.Debug("llm", "handle", handle, "step", step, "stop", resp.StopReason,
			"in", resp.Usage.InputTokens, "out", resp.Usage.OutputTokens, "cached", resp.Usage.CacheRead)

		if resp.StopReason != "tool_use" {
			reply = resp.Text()
			break
		}

		msgs = append(msgs, claude.Message{Role: "assistant", Content: resp.Content})
		var results []claude.Block
		for _, b := range resp.Content {
			if b.Type == "tool_use" {
				results = append(results, a.runTool(ctx, tc, b))
			}
		}
		msgs = append(msgs, claude.Message{Role: "user", Content: results})
	}

	reply = strings.TrimSpace(reply)
	if reply == "" {
		reply = "👍"
	}
	if err := a.store.AppendHistory(handle,
		store.Turn{Role: "user", Text: text, At: now},
		store.Turn{Role: "assistant", Text: reply, At: a.now()},
	); err != nil {
		a.log.Warn("save history", "err", err)
	}
	return SplitBubbles(reply), nil
}

func (a *Agent) runTool(ctx context.Context, tc toolCtx, call claude.Block) claude.Block {
	res := claude.Block{Type: "tool_result", ToolUseID: call.ID}
	t, ok := a.toolIndex[call.Name]
	if !ok {
		res.Content, res.IsError = "unknown tool "+call.Name, true
		return res
	}
	start := time.Now()
	out, err := t.run(ctx, a, tc, call.Input)
	a.log.Info("tool", "name", call.Name, "input", string(call.Input), "took", time.Since(start).Round(time.Millisecond), "err", err)
	if err != nil {
		res.Content, res.IsError = "error: "+err.Error(), true
		return res
	}
	b, err := json.Marshal(out)
	if err != nil {
		res.Content, res.IsError = "error: "+err.Error(), true
		return res
	}
	if len(b) > maxToolPayload {
		b = append(b[:maxToolPayload], []byte(fmt.Sprintf("… (truncated, %d bytes total)", len(b)))...)
	}
	res.Content = string(b)
	return res
}

// historyMessages converts stored turns into alternating user/assistant messages,
// merging consecutive turns of the same role (the API requires alternation).
func historyMessages(h []store.Turn) []claude.Message {
	if len(h) > historyForLLM {
		h = h[len(h)-historyForLLM:]
	}
	var out []claude.Message
	for _, t := range h {
		if len(out) == 0 && t.Role != "user" {
			continue // must start with a user message
		}
		if n := len(out); n > 0 && out[n-1].Role == t.Role {
			out[n-1].Content[0].Text += "\n" + t.Text
			continue
		}
		out = append(out, claude.Message{Role: t.Role, Content: []claude.Block{{Type: "text", Text: t.Text}}})
	}
	// The new user message is appended by the caller, so history must end with assistant.
	if n := len(out); n > 0 && out[n-1].Role == "user" {
		out = out[:n-1]
	}
	return out
}

// SplitBubbles splits a reply on "---" lines into separate iMessage bubbles.
func SplitBubbles(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, "\n---") {
		part = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "---"))
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(s)}
	}
	return out
}
