// Package research implements задача 34 — "Ziz, исследуй рынок кофеен в
// Астане": a plan of 4-8 subquestions, a few web searches and 2-4 pages read
// per subquestion, then a written report with inline [N] citations. It
// knows nothing about chat, MCP or docgen — internal/app owns the search
// MCP call and hands this package plain Go functions/strings; the result
// (Report) is turned into a docgen.DocxSpec by report.go for delivery
// through задача 30's existing doc_create path.
package research

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// Model is the same minimal shape internal/docgenai and internal/sites'
// Filler use — internal/app passes a *router.Router (local Qwen first,
// cloud on timeout/error) built the same way as задача 30b's doc_generate.
type Model interface {
	Create(context.Context, claude.Request) (*claude.Response, error)
}

// askJSON makes one single-turn tool_use call expecting exactly one call to
// toolName matching schema, and returns its raw JSON input. errHint, when
// non-empty, is folded into the prompt as a correction request.
func askJSON(ctx context.Context, model Model, system, user, toolName string, schema json.RawMessage, errHint string) (json.RawMessage, error) {
	if errHint != "" {
		user += "\n\nПредыдущий ответ был невалиден: " + errHint + " Пришли заново строго по схеме, без пояснений, без markdown."
	}
	resp, err := model.Create(ctx, claude.Request{
		MaxTokens: 2000,
		System:    []claude.Block{{Type: "text", Text: system}},
		Messages:  []claude.Message{claude.UserText(user)},
		Tools:     []claude.Tool{{Name: toolName, Description: "Строгий JSON по схеме, без пояснений", InputSchema: schema}},
	})
	if err != nil {
		return nil, err
	}
	for _, b := range resp.Content {
		if b.Type == "tool_use" && b.Name == toolName {
			return b.Input, nil
		}
	}
	text := strings.TrimSpace(resp.Text())
	if text == "" {
		return nil, fmt.Errorf("модель не вызвала %s", toolName)
	}
	return nil, fmt.Errorf("модель ответила текстом вместо %s: %s", toolName, short(text))
}

// askJSONRetry calls askJSON, runs validate over the result, and on any
// failure makes exactly one more attempt with the error folded into the
// prompt — same "один повторный запрос, иначе понятная ошибка" rule
// внутренний docgenai уже использует для doc_generate.
func askJSONRetry(ctx context.Context, model Model, system, user, toolName string, schema json.RawMessage, validate func(json.RawMessage) error) (json.RawMessage, error) {
	raw, err := askJSON(ctx, model, system, user, toolName, schema, "")
	if err == nil {
		err = validate(raw)
	}
	if err == nil {
		return raw, nil
	}
	raw2, err2 := askJSON(ctx, model, system, user, toolName, schema, err.Error())
	if err2 != nil {
		return nil, err2
	}
	if verr := validate(raw2); verr != nil {
		return nil, verr
	}
	return raw2, nil
}

func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
