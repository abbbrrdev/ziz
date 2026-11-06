// Package router sends each model call to the cheapest model that can handle
// it: a local model (e.g. Qwen via Ollama) first, the cloud model (GPT/Claude)
// when the task is too hard. It implements agent.LLM, so the agent does not
// know it is talking to two models.
//
// Escalation to the cloud happens when:
//   - the local model asks for it (it gets an extra "escalate" tool),
//   - the local model fails: error, timeout, empty answer, broken tool call,
//   - the message is large (long text, long history), or the turn already took
//     many steps (the small model is going in circles),
//   - an earlier call in the same turn was escalated (a task never moves back).
package router

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

type LLM interface {
	Create(ctx context.Context, req claude.Request) (*claude.Response, error)
}

const (
	ModeLocalFirst = "local-first" // default when a local model is configured
	ModeCloud      = "cloud"       // local model off
	ModeLocal      = "local"       // never use the cloud (for tests/offline)
)

const escalateTool = "escalate"

type Router struct {
	Local, Cloud LLM
	Mode         string
	Timeout      time.Duration // per local call
	MaxLocalStep int           // local model may make at most this many calls in one turn
	MaxInput     int           // characters of the latest user message the local model takes
	Log          *slog.Logger
}

func (r *Router) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	turn := claude.TurnFrom(ctx)
	if turn == nil {
		turn = &claude.Turn{} // e.g. doctor or briefing: a one-off call
	}
	turn.Steps++

	if reason := r.cloudReason(turn, req); reason != "" {
		if reason != "mode" && reason != "sticky" {
			r.escalate(turn, reason)
		}
		return r.cloud(ctx, turn, req)
	}

	resp, err := r.local(ctx, req)
	if err != nil {
		if r.Mode == ModeLocal {
			return nil, err
		}
		r.escalate(turn, "local error: "+short(err.Error()))
		return r.cloud(ctx, turn, req)
	}
	if reason := r.reject(resp, req); reason != "" && r.Mode != ModeLocal {
		r.escalate(turn, reason)
		return r.cloud(ctx, turn, req)
	}
	turn.Local++
	r.Log.Debug("llm route", "model", "local", "step", turn.Steps)
	return resp, nil
}

// cloudReason decides before calling the local model.
func (r *Router) cloudReason(turn *claude.Turn, req claude.Request) string {
	switch {
	case r.Mode == ModeCloud || r.Local == nil:
		return "mode"
	case r.Mode == ModeLocal:
		return ""
	case turn.Cloud:
		return "sticky"
	case turn.Steps > r.MaxLocalStep:
		return "too many steps"
	case len([]rune(lastUserText(req))) > r.MaxInput:
		return "long message"
	}
	return ""
}

func (r *Router) local(ctx context.Context, req claude.Request) (*claude.Response, error) {
	lreq := req
	if r.Mode != ModeLocal {
		lreq.Tools = append(slices.Clone(req.Tools), claude.Tool{
			Name: escalateTool,
			Description: "Передать этот запрос старшей, более умной модели. Вызывай, если: нужно много шагов или планирование " +
				"(подбор и сравнение вариантов, бронь, расписание на несколько дней), сложное рассуждение или расчёт, " +
				"длинный или важный текст (письмо, жалоба, договор), ты не уверен в ответе или не понимаешь, что нужно. " +
				"Простые вещи (болтовня, напоминание, погода, курс, один поиск) делай сам.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string","description":"коротко: почему нужна старшая модель"}}}`),
		})
	}
	tctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	return r.Local.Create(tctx, lreq)
}

// reject checks a local answer and returns why it is not good enough.
func (r *Router) reject(resp *claude.Response, req claude.Request) string {
	known := map[string]bool{}
	for _, t := range req.Tools {
		known[t.Name] = true
	}
	hasText := false
	for _, b := range resp.Content {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				hasText = true
			}
		case "tool_use":
			if b.Name == escalateTool {
				var p struct{ Reason string }
				_ = json.Unmarshal(b.Input, &p)
				if p.Reason == "" {
					p.Reason = "asked"
				}
				return "local asked: " + short(p.Reason)
			}
			if !known[b.Name] {
				return "unknown tool " + b.Name
			}
			if !json.Valid(b.Input) {
				return "broken tool arguments"
			}
		}
	}
	if resp.StopReason != "tool_use" && !hasText {
		return "empty answer"
	}
	return ""
}

func (r *Router) cloud(ctx context.Context, turn *claude.Turn, req claude.Request) (*claude.Response, error) {
	r.Log.Debug("llm route", "model", "cloud", "step", turn.Steps)
	return r.Cloud.Create(ctx, req)
}

func (r *Router) escalate(turn *claude.Turn, reason string) {
	if !turn.Cloud {
		turn.Cloud, turn.Reason = true, reason
		r.Log.Info("llm escalated to cloud", "reason", reason, "step", turn.Steps)
	}
}

func lastUserText(req claude.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role != "user" {
			continue
		}
		var sb strings.Builder
		for _, b := range m.Content {
			if b.Type == "text" {
				sb.WriteString(b.Text)
			}
		}
		if sb.Len() > 0 {
			return sb.String()
		}
	}
	return ""
}

func short(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}
