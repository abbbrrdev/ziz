package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// Planning is задача "desktop ux round 3" п.1: a live test showed the
// executor model itself browsing to a weather site for facts, even with
// prompt-only guidance ("prepare the text yourself" — задача round 2) —
// prompts alone weren't reliable enough. So content preparation moves into
// code: a cheap one-shot planning call decides *before* AgentDesktopRunner
// ever touches a snapshot whether the task needs real content (a report, a
// weather/rate figure, something written) and, if so, the server fetches
// that content itself through ContentPreparer — the ordinary Ziz agent and
// its tools (weather, rates, web search, documents), the same path chat
// messages use — and hands the executor ready text to paste, never a bare
// instruction to go find facts.

// plan is what the one-shot planning call decides.
type plan struct {
	Action         string `json:"action"` // what to physically do on the computer, content aside
	NeedsContent   bool   `json:"needs_content"`
	ContentRequest string `json:"content_request"` // what to prepare, when NeedsContent
}

// ContentResult is ready-to-paste text an agent turn produced, plus which
// tools it used — purely for the "desktop: content" log (п.1г).
type ContentResult struct {
	Text  string
	Tools []string
}

// ContentPreparer drafts ready text for a computer task that needs real
// content, using the ordinary Ziz agent's own tools (weather, rates, web
// search, documents) — never the desktop executor itself, which has no
// access to any of that and would otherwise invent facts or browse the web
// for them (the exact bug this fixes). nil on AgentDesktopRunner disables
// planning/content-prep entirely — the executor behaves as before.
type ContentPreparer interface {
	Prepare(ctx context.Context, info Info, request string) (ContentResult, error)
}

const planSystem = `Ты — планировщик задач на компьютере человека. По просьбе определи:
1) action — что физически сделать на компьютере (открыть, кликнуть, напечатать, переключиться и т.п.), без самого текста содержания;
2) needs_content — true, если для задачи нужен готовый текст: ЛЮБАЯ просьба «напиши/составь/сделай отчёт/письмо/текст/заметку/список о …» — это needs_content=true, даже если тема простая или звучит коротко (например «напиши отчёт о погоде», «составь список покупок», «напиши заметку про идею для подарка»); false — только если задача вообще не про текст (просто открыть/нажать/починить что-то, например «открой YouTube») или человек уже продиктовал весь нужный текст целиком в своей просьбе (тогда печатать/вставлять то, что он сказал, — не содержание, которое нужно готовить);
3) content_request — если needs_content: коротко и точно, какой текст подготовить (тема, какие факты нужны, объём); иначе пустая строка.
Отвечай только одним вызовом инструмента plan, без пояснений.`

const planToolSchema = `{"type":"object","required":["action","needs_content","content_request"],"properties":{
	"action":{"type":"string"},
	"needs_content":{"type":"boolean"},
	"content_request":{"type":"string"}
}}`

// planTask makes the one-shot decision. A model that doesn't call the plan
// tool (replies with plain text, or errors) degrades to "just do the
// instruction as given, no content prep" — planning failing must never
// block the task itself.
func (a *AgentDesktopRunner) planTask(ctx context.Context, instruction string) plan {
	fallback := plan{Action: instruction}
	resp, err := a.LLM.Create(ctx, claude.Request{
		Model: a.Model, MaxTokens: 400,
		System:   []claude.Block{{Type: "text", Text: planSystem}},
		Messages: []claude.Message{claude.UserText("Просьба: " + instruction)},
		Tools:    []claude.Tool{{Name: "plan", Description: "Решение о задаче и о том, нужен ли готовый текст.", InputSchema: json.RawMessage(planToolSchema)}},
	})
	if err != nil {
		return fallback
	}
	for _, b := range resp.Content {
		if b.Type != "tool_use" || b.Name != "plan" {
			continue
		}
		var p plan
		if json.Unmarshal(b.Input, &p) != nil {
			return fallback
		}
		if strings.TrimSpace(p.Action) == "" {
			p.Action = instruction
		}
		return p
	}
	return fallback
}

// prepareContent runs planTask and, when it calls for ready content, asks
// ContentPreparer for it — returning the text to hand the executor. A
// failed plan call just falls back to running the instruction as given
// (planning failing must never block a task that didn't need content
// anyway). But once the plan says needs_content=true, failing to actually
// get that text is fatal to the whole task (задача "desktop ux round 4"
// п.3) — the executor must never be started to go ask the person for a
// text it was supposed to receive ready-made; err is non-nil in that case
// and action/readyText are meaningless.
func (a *AgentDesktopRunner) prepareContent(ctx context.Context, info Info, instruction string) (action, readyText string, err error) {
	if a.ContentPrep == nil {
		return instruction, "", nil
	}
	p := a.planTask(ctx, instruction)
	if a.Log != nil {
		a.Log.Info("desktop: plan", "action", p.Action, "needs_content", p.NeedsContent, "content_request", p.ContentRequest)
	}
	if !p.NeedsContent {
		return p.Action, "", nil
	}
	if strings.TrimSpace(p.ContentRequest) == "" {
		return "", "", errors.New("не смог подготовить текст: планировщик не указал, что готовить")
	}
	result, perr := a.ContentPrep.Prepare(ctx, info, p.ContentRequest)
	if a.Log != nil {
		a.Log.Info("desktop: content", "request", p.ContentRequest, "tools", result.Tools,
			"text_len", len([]rune(result.Text)), "err", perr, "owner_present", info.Owner != "")
	}
	if perr != nil {
		return "", "", fmt.Errorf("не смог подготовить текст: %w", perr)
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", "", errors.New("не смог подготовить текст: получил пустой ответ")
	}
	return p.Action, result.Text, nil
}

// taskMessage is the first user-turn text the executor sees. readyText,
// when non-empty, is folded in with an explicit "don't go looking for this
// yourself" instruction (п.1б) — paired with agentDesktopSystem's matching
// permanent rule against browsing for facts.
func taskMessage(action, readyText string) string {
	if readyText == "" {
		return "Задача: " + action
	}
	return fmt.Sprintf("Задача: %s\n\nТекст уже готов (его подготовил сервер его собственными инструментами) — вставь его инструментом paste как есть, слово в слово, не меняй и не сокращай. НЕ ищи и не проверяй эту информацию сам, не открывай сайты за фактами — открывай сайт только если это сама цель действия (например сайт документа, куда нужно вставить текст):\n\n%s", action, readyText)
}
