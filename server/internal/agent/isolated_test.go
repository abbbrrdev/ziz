package agent

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/store"
)

// TestIsolatedAnswerKeepsHistoryAndMemoryOut is задача "desktop ux round 4"
// п.2: a content-prep request must never show up in a person's real chat
// history — IsolatedAnswer must not load their past history into the
// prompt and must not append this exchange to it afterward.
func TestIsolatedAnswerKeepsHistoryAndMemoryOut(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Готовый текст."}}}}}
	a, st := newTestAgent(t, llm)
	now := time.Now()
	if err := st.AppendHistory("tg:1", store.Turn{Role: "user", Text: "привет", At: now}, store.Turn{Role: "assistant", Text: "привет!", At: now}); err != nil {
		t.Fatal(err)
	}
	before := len(st.User("tg:1", 0).History)

	got, err := a.IsolatedAnswer(context.Background(), "tg:1", "отчёт о погоде в Астане")
	if err != nil || got != "Готовый текст." {
		t.Fatalf("IsolatedAnswer = %q, %v", got, err)
	}

	req := llm.reqs[0]
	if len(req.Messages) != 1 || req.Messages[0].Content[0].Text != "отчёт о погоде в Астане" {
		t.Fatalf("past history leaked into the prompt: %#v", req.Messages)
	}
	if after := len(st.User("tg:1", 0).History); after != before {
		t.Fatalf("history changed: before=%d after=%d — the service call must not be recorded", before, after)
	}
}

// TestIsolatedAnswerOwnerKnownOffersPersonalToolsButNeverComputerTask: with
// a handle, personal tools (e.g. remember) are reachable — just not
// computer_task, which would let a content-prep turn recurse into another
// desktop task.
func TestIsolatedAnswerOwnerKnownOffersPersonalToolsButNeverComputerTask(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ok"}}}}}
	a, _ := newTestAgent(t, llm)
	if _, err := a.IsolatedAnswer(context.Background(), "tg:1", "что-нибудь"); err != nil {
		t.Fatal(err)
	}
	var sawRemember bool
	for _, tl := range llm.reqs[0].Tools {
		if tl.Name == "computer_task" {
			t.Fatal("computer_task must never be offered inside content-prep (recursion risk)")
		}
		if tl.Name == "remember" {
			sawRemember = true
		}
	}
	if !sawRemember {
		t.Fatal("a known owner should still get their personal tools (e.g. remember)")
	}
}

// TestIsolatedAnswerNoOwnerOnlyGenericTools is задача "desktop ux round 4"
// п.1: an unlinked device (handle == "") gets only tools that need no
// personal identity — weather, rates, search — never mail/calendar/remember.
func TestIsolatedAnswerNoOwnerOnlyGenericTools(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ok"}}}}}
	a, _ := newTestAgent(t, llm)
	if _, err := a.IsolatedAnswer(context.Background(), "", "курс доллара"); err != nil {
		t.Fatal(err)
	}
	for _, tl := range llm.reqs[0].Tools {
		if !genericToolAllowed(tl.Name) {
			t.Fatalf("personal/action tool %q offered with no owner", tl.Name)
		}
	}
}
