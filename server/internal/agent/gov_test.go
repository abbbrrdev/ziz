package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/gov"
)

func newTestGov(t *testing.T, a *Agent) (*gov.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := gov.Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.SetGov(s)
	return s, dir
}

func TestDocAddIgnoresAndNeverPersistsDocumentNumbers(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, dir := newTestGov(t, a)
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "doc_add", Input: json.RawMessage(`{
		"type":"insurance","expires_on":"2027-03-12","make":"Toyota","model":"Camry","plate":"123 ABC 01",
		"iin":"950101123456","document_number":"AB12345"
	}`)})
	if result.IsError || strings.Contains(result.Content, "950101123456") || strings.Contains(result.Content, "AB12345") {
		t.Fatalf("doc_add = %+v", result)
	}
	docs := s.List("tg:1")
	if len(docs) != 1 || docs[0].Plate != "123ABC01" || docs[0].Make != "Toyota" {
		t.Fatalf("documents = %+v", docs)
	}
	b, err := os.ReadFile(dir + "/gov.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "950101123456") || strings.Contains(string(b), "AB12345") {
		t.Fatalf("sensitive document data was persisted: %s", b)
	}
}

func TestIncomingDocumentNumbersNeverEnterHistory(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Понял"}}}}}
	a, st := newTestAgent(t, llm)
	if _, err := a.Handle(context.Background(), "tg:1", "ИИН 950101123456, номер паспорта AB12345; права заканчиваются 12.03.2027"); err != nil {
		t.Fatal(err)
	}
	if got := st.User("tg:1", 0).History; len(got) != 2 || strings.Contains(got[0].Text, "950101123456") || strings.Contains(got[0].Text, "AB12345") {
		t.Fatalf("history = %+v", got)
	}
	request := llm.reqs[0]
	input := request.Messages[len(request.Messages)-1].Content[0].Text
	if strings.Contains(input, "950101123456") || strings.Contains(input, "AB12345") || !strings.Contains(input, "12.03.2027") {
		t.Fatalf("model input = %q", input)
	}
}

func TestReminderRejectsDocumentNumber(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "set_reminder", Input: json.RawMessage(`{"at":"2099-03-12 12:00","text":"ИИН 950101123456"}`)})
	if !result.IsError || len(st.PendingReminders("tg:1")) != 0 {
		t.Fatalf("sensitive reminder must not persist: %+v", result)
	}
}

func TestGovGuideLoadsRequestedLanguage(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	newTestGov(t, a)
	for _, language := range []string{"ru", "kk"} {
		out, err := a.toolIndex["gov_guide"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"topic":"auto_insurance","language":"`+language+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		guide := out.(map[string]any)
		if guide["official_url"] == "" || guide["title"] == "" {
			t.Fatalf("guide %s = %#v", language, guide)
		}
	}
}
