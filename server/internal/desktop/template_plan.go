package desktop

import (
	"context"
	"encoding/json"

	"github.com/rauan/ziz/internal/claude"
)

// TemplatePlan is задача 46 п.2's planner decision: a document_from_template
// task names both a template file and one or more source files on the
// person's own computer — anything else (ordinary computer control) isn't.
type TemplatePlan struct {
	IsTemplateTask bool     `json:"is_template_task"`
	TemplateFile   string   `json:"template_file"`
	SourceFiles    []string `json:"source_files"`
	Output         string   `json:"output"` // google_docs | docx
}

var templatePlanSystem = mustLoadPrompt("template_plan.md")

const templatePlanSchema = `{"type":"object","required":["is_template_task","template_file","source_files","output"],"properties":{
	"is_template_task":{"type":"boolean"},
	"template_file":{"type":"string"},
	"source_files":{"type":"array","items":{"type":"string"}},
	"output":{"type":"string","enum":["google_docs","docx"]}
}}`

// classify makes the one-shot "is this a document_from_template task"
// decision, on the person's own original words (see Run) — never on a
// rewritten GUI instruction. A model that doesn't call the tool (replies
// with plain text, errors) degrades to "not a template task" — exactly
// like a false classification would, letting DispatchRunner fall through
// to the ordinary agent-desktop executor rather than ever blocking a real
// task; reason is always non-empty when matched is false, and always
// logged by Run (задача 46 доводка round 2 п.3).
func (t *TemplateDocRunner) classify(ctx context.Context, text string) (plan TemplatePlan, reason string) {
	resp, err := t.LLM.Create(ctx, claude.Request{
		Model: t.Model, MaxTokens: 400,
		System:   []claude.Block{{Type: "text", Text: templatePlanSystem}},
		Messages: []claude.Message{claude.UserText("Request: " + text)},
		Tools:    []claude.Tool{{Name: "template_plan", Description: "Решение о том, нужен ли документ по образцу, и какие файлы для этого использовать.", InputSchema: json.RawMessage(templatePlanSchema)}},
	})
	if err != nil {
		return TemplatePlan{}, "модель не ответила: " + err.Error()
	}
	for _, b := range resp.Content {
		if b.Type != "tool_use" || b.Name != "template_plan" {
			continue
		}
		var p TemplatePlan
		if jerr := json.Unmarshal(b.Input, &p); jerr != nil {
			return TemplatePlan{}, "битый ответ модели: " + jerr.Error()
		}
		if !p.IsTemplateTask {
			return p, "не назвал оба файла по имени"
		}
		return p, ""
	}
	return TemplatePlan{}, "модель не вызвала template_plan"
}
