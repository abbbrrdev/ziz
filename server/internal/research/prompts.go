package research

import (
	"encoding/json"
	"fmt"
	"strings"
)

const noInvent = "Не выдумывай цифры, даты и факты — только то, что есть в источниках ниже; если источников нет " +
	"или они противоречат друг другу, прямо так и напиши. Пиши по-русски, коротко и по делу."

func planPrompt(req Request) (system, user string) {
	system = fmt.Sprintf(`Ты составляешь план исследования по теме. Вызови ровно один инструмент research_plan.
subquestions — от %d до %d подвопросов, каждый {"question":"...", "queries":["1-2 хороших поисковых запроса"]}.
Подвопросы должны покрывать тему с разных сторон (не дублировать друг друга), запросы — короткие, конкретные,
на том языке, на котором скорее всего есть источники (для казахстанских тем — часто русский).`, MinSubquestions, MaxSubquestions)
	user = fmt.Sprintf("Тема исследования: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Подробности: %q.", req.Details)
	}
	return system, user
}

func planSchema() json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"object","required":["subquestions"],"properties":{
		"subquestions":{"type":"array","minItems":%d,"maxItems":%d,"items":{"type":"object","required":["question","queries"],
			"properties":{"question":{"type":"string"},"queries":{"type":"array","minItems":1,"maxItems":2,"items":{"type":"string"}}}}}}}`,
		MinSubquestions, MaxSubquestions))
}

// answerPrompt builds the per-subquestion synthesis prompt — sources are
// numbered [N] starting at the report-wide offset so citations stay unique
// across the whole document, not just within one subquestion.
func answerPrompt(topic, question string, sources []Source, texts map[int]string) (system, user string) {
	system = `Ответь на подвопрос исследования, используя ТОЛЬКО пронумерованные источники ниже. Вызови ровно один
инструмент research_answer: answer — связный ответ на русском, каждый факт со ссылкой на источник в квадратных
скобках сразу после него, например «рынок вырос на 12% [2]»; contradictions — необязательно, если источники
расходятся в фактах, опиши расхождение здесь явно (не выбирай тихо одну версию). ` + noInvent
	var b strings.Builder
	fmt.Fprintf(&b, "Тема исследования: %q. Подвопрос: %q.\n\nИсточники:\n", topic, question)
	for _, s := range sources {
		if text, ok := texts[s.N]; ok {
			fmt.Fprintf(&b, "[%d] %s (%s)\n%s\n\n", s.N, s.Title, s.URL, text)
		}
	}
	if len(texts) == 0 {
		b.WriteString("(источников не нашлось — ответь, что по этому подвопросу ничего найти не удалось)")
	}
	return system, b.String()
}

func answerSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["answer"],"properties":{
		"answer":{"type":"string"},"contradictions":{"type":"string"}}}`)
}

// summaryPrompt builds the final synthesis call — short executive summary
// (used both at the top of the .docx and as the 5-7 line chat message) and
// an optional comparison table when the topic is inherently comparative.
func summaryPrompt(topic string, subs []SubReport) (system, user string) {
	system = `Напиши краткий вывод исследования — 5-7 строк, без markdown, по-русски: главное, что узнали, самое
важное для читателя. Вызови ровно один инструмент research_summary: summary — сам вывод; table — необязательно,
только если тема сравнительная (например сравнение банков/тарифов/вариантов) — {"headers":[...],"rows":[[...]]},
каждая строка той же длины, что headers; comparison_note — необязательная короткая пометка под таблицей. ` + noInvent
	var b strings.Builder
	fmt.Fprintf(&b, "Тема: %q.\n\nОтветы по подвопросам:\n", topic)
	for _, s := range subs {
		fmt.Fprintf(&b, "- %s: %s\n", s.Question, s.Answer)
	}
	return system, b.String()
}

func summarySchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["summary"],"properties":{
		"summary":{"type":"string"},
		"comparison_note":{"type":"string"},
		"table":{"type":"object","properties":{
			"headers":{"type":"array","items":{"type":"string"}},
			"rows":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}}}}`)
}
