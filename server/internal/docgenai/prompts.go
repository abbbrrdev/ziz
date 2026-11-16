package docgenai

import (
	"encoding/json"
	"fmt"
	"strings"
)

const noInventSuffix = "Не выдумывай точные даты, цифры, имена и названия, если их нет в контексте ниже — " +
	"в таком случае пиши общими словами. Пиши по-"

func factsBlock(facts string) string {
	if strings.TrimSpace(facts) == "" {
		return ""
	}
	return "\n\nФакты из поиска (используй при наличии, не выдумывай сверх них, источник не самый надёжный — " +
		"перепроверяй правдоподобность сама):\n" + facts
}

// pptxPlanPrompt asks for a title + per-slide layout from the closed pptx
// vocabulary (задача 30: title, bullets, two_columns, big_number, image,
// quote, closing). "image" is allowed here — whether it actually gets a
// photo is decided later in Generate, per ZIZ_DOCS_IMAGES and availability.
func pptxPlanPrompt(req Request, facts string) (system, user string) {
	lang := languageName(req.Language)
	system = fmt.Sprintf(`Ты составляешь план презентации PowerPoint из %d слайдов. Вызови ровно один инструмент doc_plan.
title — короткое название презентации. slides — массив ровно из %d объектов {"layout":..., "topic":...}.
layout — ТОЛЬКО одно из: title, bullets, two_columns, big_number, image, quote, closing. Первый слайд обычно
title, последний — closing. "image" выбирай редко (не больше, чем на каждый второй слайд) и только когда для
темы слайда реально существует фотографируемый предмет/место/человек — иначе bullets. topic — одна фраза о
содержании слайда (не сам текст, просто бриф для следующего шага). %s%s`, req.defaultSize(), req.defaultSize(), noInventSuffix, lang)
	user = fmt.Sprintf("Тема презентации: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Подробности: %q.", req.Details)
	}
	if req.Audience != "" {
		user += fmt.Sprintf(" Аудитория: %s.", req.Audience)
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
	system = fmt.Sprintf(`Ты составляешь план документа Word из %d разделов. Вызови ровно один инструмент doc_plan.
title — короткое название документа. sections — массив ровно из %d объектов {"type":..., "topic":...}.
type — ТОЛЬКО одно из: heading, paragraph, bullet_list, numbered_list, checklist, table. Обычно каждый раздел
начинается с heading, за которым следует другой тип в следующем разделе — но можно и один heading с несколькими
paragraph/list разделами подряд. topic — одна фраза о содержании раздела. %s%s`, req.defaultSize(), req.defaultSize(), noInventSuffix, lang)
	user = fmt.Sprintf("Тема документа: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Подробности: %q.", req.Details)
	}
	if req.Audience != "" {
		user += fmt.Sprintf(" Аудитория: %s.", req.Audience)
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
	system = fmt.Sprintf(`Ты составляешь схему таблицы Excel. Вызови ровно один инструмент doc_plan.
title — короткое название. sheets — 1-2 листа, каждый {"name":..., "topic":..., "columns":[{"name":...,"type":...}]}.
column type — ТОЛЬКО одно из: text, number, money_kzt, date, percent. Около %d колонок на лист, подходящих теме.
topic — одна фраза о содержании листа (для следующего шага — какие строки придумать). %s%s`, 4, noInventSuffix, lang)
	user = fmt.Sprintf("Тема таблицы: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Подробности: %q.", req.Details)
	}
	user += fmt.Sprintf(" Примерно %d строк примера на лист.", req.defaultSize())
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
	system = fmt.Sprintf(`Наполни один слайд презентации «%s» (раскладка %s). Вызови ровно один инструмент doc_fill
с полями, подходящими этой раскладке (как у docgen.Slide): title (title,bullets,two_columns,big_number,closing),
subtitle (title,closing), bullets (до 6 пунктов, каждый до 12 слов, только для bullets), left_title/left и
right_title/right (two_columns, до 6 пунктов в каждой колонке), number+caption (big_number), quote+author (quote),
caption (image — короткое описание того, что должно быть на фото, для подбора). Лишние поля не присылай. %s%s`,
		docTitle, layout, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Тема слайда: %q.", topic)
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
	system = fmt.Sprintf(`Наполни один раздел документа «%s» (тип %s). Вызови ровно один инструмент doc_fill с полями,
подходящими этому типу (как у docgen.Block): level+text (heading, level 1-3), text (paragraph), items (bullet_list/
numbered_list), items+checked (checklist, checked — булевы той же длины, необязательно), table {header,rows}
(table, rows — [][]string, все строки той же длины, что header). Лишние поля не присылай. %s%s`,
		docTitle, blockType, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Тема раздела: %q.", topic)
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
	system = fmt.Sprintf(`Придумай строки для листа %q таблицы «%s». Колонки по порядку: %s. Вызови ровно один
инструмент doc_fill: rows — массив из %d массивов (по одному значению на колонку, в том же порядке); money_kzt/
number — числа без форматирования, date — строка ГГГГ-ММ-ДД, text — строка. totals — необязательная итоговая
строка той же длины, что колонок; для числовых колонок можно формулу Excel строкой, начинающейся с "=", например
"=SUM(B2:B%d)" (адрес диапазона считай по числу строк: данные занимают строки 2..%d, т.к. строка 1 — шапка).
chart — необязательный {"type":"bar"|"pie","title":...,"category_column":N,"value_column":M} (N/M — номер колонки
с 1), если среди колонок есть и категория (текст), и число. %s%s`,
		sheetName, docTitle, strings.Join(columns, ", "), rows, rows+1, rows+1, noInventSuffix, languageName(lang))
	user = fmt.Sprintf("Тема листа: %q.", topic)
	return system, user + factsBlock(facts)
}

func xlsxFillSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["rows"],"properties":{
		"rows":{"type":"array","items":{"type":"array"}},
		"totals":{"type":"array"},
		"chart":{"type":"object","properties":{"type":{"type":"string","enum":["bar","pie"]},"title":{"type":"string"},
			"category_column":{"type":"integer"},"value_column":{"type":"integer"}}}}}`)
}
