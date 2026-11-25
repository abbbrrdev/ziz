package research

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/research/prompts"
)

// mustLoadPrompt reads one of prompts/*.md at package init — a read error
// here means a broken build, not a runtime condition.
func mustLoadPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("research/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
}

var (
	noInvent    = mustLoadPrompt("noinvent.md")
	planSystem  = mustLoadPrompt("plan.md")
	answerBase  = mustLoadPrompt("answer.md")
	summaryBase = mustLoadPrompt("summary.md")
)

func planPrompt(req Request) (system, user string) {
	system = fmt.Sprintf(planSystem, MinSubquestions, MaxSubquestions)
	user = fmt.Sprintf("Research topic: %q.", req.Topic)
	if req.Details != "" {
		user += fmt.Sprintf(" Details: %q.", req.Details)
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
	system = answerBase + noInvent
	var b strings.Builder
	fmt.Fprintf(&b, "Research topic: %q. Subquestion: %q.\n\nSources:\n", topic, question)
	for _, s := range sources {
		if text, ok := texts[s.N]; ok {
			fmt.Fprintf(&b, "[%d] %s (%s)\n%s\n\n", s.N, s.Title, s.URL, text)
		}
	}
	if len(texts) == 0 {
		b.WriteString("(no sources found — answer that nothing could be found for this subquestion)")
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
	system = summaryBase + noInvent
	var b strings.Builder
	fmt.Fprintf(&b, "Topic: %q.\n\nAnswers per subquestion:\n", topic)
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
