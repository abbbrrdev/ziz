// Package docgenai writes document CONTENT for задача 30b's doc_generate:
// a "plan" call picks a title and a closed-vocabulary layout per section/
// slide/sheet, then one "fill" call per unit writes that unit's content —
// both as a strict tool_use JSON call, reusing internal/docgen's own spec
// types as the wire schema wherever possible. It knows nothing about chat,
// storage or which concrete model it is talking to (Model is the same
// minimal shape internal/sites' Filler uses) — internal/app wires it to a
// real *router.Router (local Qwen first, cloud on timeout/error).
package docgenai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// Model is implemented by whatever internal/app configures — typically a
// *router.Router local-first/cloud/local instance dedicated to generation,
// separate from the main chat's. See docs/tasks/30b-doc-generate.md.
type Model interface {
	Create(context.Context, claude.Request) (*claude.Response, error)
}

// askJSON makes one single-turn tool_use call expecting exactly one call to
// toolName matching schema, and returns its raw JSON input. errHint, when
// non-empty, is folded into the user prompt as a correction request — this
// is the one allowed retry after an invalid previous answer (задача 30b).
func askJSON(ctx context.Context, model Model, system, user, toolName string, schema json.RawMessage, errHint string) (json.RawMessage, error) {
	if errHint != "" {
		user += "\n\nПредыдущий ответ был невалиден: " + errHint + " Пришли заново строго по схеме, без пояснений, без markdown."
	}
	resp, err := model.Create(ctx, claude.Request{
		MaxTokens: 1800,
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
// failure (API error, bad JSON, or a failed validate) makes exactly one
// more attempt with the error folded into the prompt — задача 30b's "один
// повторный запрос с текстом ошибки, иначе понятная ошибка пользователю".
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
