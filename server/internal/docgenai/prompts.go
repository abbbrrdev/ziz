package docgenai

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/docgenai/prompts"
)

// mustLoadPrompt reads one of prompts/*.md at package init — a read error
// here means a broken build, not a runtime condition.
func mustLoadPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("docgenai/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
}

var (
	noInventSuffix = mustLoadPrompt("noinvent_suffix.md")
	pptxPlanBase   = mustLoadPrompt("pptx_plan.md")
	docxPlanBase   = mustLoadPrompt("docx_plan.md")
	xlsxPlanBase   = mustLoadPrompt("xlsx_plan.md")
	pptxFillBase   = mustLoadPrompt("pptx_fill.md")
	docxFillBase   = mustLoadPrompt("docx_fill.md")
	xlsxFillBase   = mustLoadPrompt("xlsx_fill.md")
)

func factsBlock(facts string) string {
	if strings.TrimSpace(facts) == "" {
		return ""
	}
	return "\n\nFacts from search (use them if present, never invent beyond them, the source isn't the most reliable — " +
		"double-check plausibility yourself):\n" + facts
}

// pptxPlanPrompt asks for a title + per-slide layout from the closed pptx
// vocabulary (задача 30: title, bullets, two_columns, big_number, image,
// quote, closing). "image" is allowed here — whether it actually gets a
// photo is decided later in Generate, per ZIZ_DOCS_IMAGES and availability.
func pptxPlanPrompt(req Request, facts string) (system, user string) {
	lang := languageName(req.Language)
	system = fmt.Sprintf(pptxPlanBase, req.defaultSize(), req.defaultSize(), noInventSuffix, lang)
	user = fmt.Sprintf("Presentation topic: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Details: %q.", req.Details)
	}
	if req.Audience != "" {
		user += fmt.Sprintf(" Audience: %s.", req.Audience)
	}
	return system, user + factsBlock(facts)
}

func pptxPlanSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["title","slides"],"properties":{
		"title":{"type":"string"},
		"slides":{"type":"array","items":{"type":"object","required":["layout","topic"],"properties":{
			"layout":{"type":"string","enum":["title","bullets","two_columns","big_number","image","quote","closing"]},
			"topic":{"type":"string"}}}}}}`)
}

func docxPlanPrompt(req Request, facts string) (system, user string) {
	lang := languageName(req.Language)
	system = fmt.Sprintf(docxPlanBase, req.defaultSize(), req.defaultSize(), noInventSuffix, lang)
	user = fmt.Sprintf("Document topic: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Details: %q.", req.Details)
	}
	if req.Audience != "" {
		user += fmt.Sprintf(" Audience: %s.", req.Audience)
	}
	return system, user + factsBlock(facts)
}

func docxPlanSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["title","sections"],"properties":{
		"title":{"type":"string"},
		"sections":{"type":"array","items":{"type":"object","required":["type","topic"],"properties":{
			"type":{"type":"string","enum":["heading","paragraph","bullet_list","numbered_list","checklist","table"]},
			"topic":{"type":"string"}}}}}}`)
}

func xlsxPlanPrompt(req Request, facts string) (system, user string) {
	lang := languageName(req.Language)
	system = fmt.Sprintf(xlsxPlanBase, 4, noInventSuffix, lang)
	user = fmt.Sprintf("Table topic: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Details: %q.", req.Details)
	}
	user += fmt.Sprintf(" About %d example rows per sheet.", req.defaultSize())
	return system, user + factsBlock(facts)
}

func xlsxPlanSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["title","sheets"],"properties":{
		"title":{"type":"string"},
		"sheets":{"type":"array","minItems":1,"maxItems":4,"items":{"type":"object","required":["name","topic","columns"],"properties":{
			"name":{"type":"string"},"topic":{"type":"string"},
			"columns":{"type":"array","items":{"type":"object","required":["name","type"],"properties":{
				"name":{"type":"string"},"type":{"type":"string","enum":["text","number","money_kzt","date","percent"]}}}}}}}}}`)
}

// ---- fill prompts ----

func pptxFillPrompt(docTitle, layout, topic string, lang, facts string) (system, user string) {
	system = fmt.Sprintf(pptxFillBase, docTitle, layout, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Slide topic: %q.", topic)
	return system, user + factsBlock(facts)
}

func pptxFillSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{
		"title":{"type":"string"},"subtitle":{"type":"string"},
		"bullets":{"type":"array","maxItems":6,"items":{"type":"string"}},
		"left_title":{"type":"string"},"left":{"type":"array","maxItems":6,"items":{"type":"string"}},
		"right_title":{"type":"string"},"right":{"type":"array","maxItems":6,"items":{"type":"string"}},
		"number":{"type":"string"},"caption":{"type":"string"},
		"quote":{"type":"string"},"author":{"type":"string"}}}`)
}

func docxFillPrompt(docTitle, blockType, topic string, lang, facts string) (system, user string) {
	system = fmt.Sprintf(docxFillBase, docTitle, blockType, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Section topic: %q.", topic)
	return system, user + factsBlock(facts)
}

func docxFillSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{
		"level":{"type":"integer"},"text":{"type":"string"},
		"items":{"type":"array","items":{"type":"string"}},
		"checked":{"type":"array","items":{"type":"boolean"}},
		"table":{"type":"object","properties":{"header":{"type":"array","items":{"type":"string"}},
			"rows":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}}}}`)
}

func xlsxFillPrompt(docTitle, sheetName, topic string, columns []string, rows int, lang, facts string) (system, user string) {
	system = fmt.Sprintf(xlsxFillBase,
		sheetName, docTitle, strings.Join(columns, ", "), rows, rows+1, rows+1, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Sheet topic: %q.", topic)
	return system, user + factsBlock(facts)
}

func xlsxFillSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["rows"],"properties":{
		"rows":{"type":"array","items":{"type":"array"}},
		"totals":{"type":"array"},
		"chart":{"type":"object","properties":{"type":{"type":"string","enum":["bar","pie"]},"title":{"type":"string"},
			"category_column":{"type":"integer"},"value_column":{"type":"integer"}}}}}`)
}
