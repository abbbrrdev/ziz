package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestSetLanguageExplicitOverridesImmediately(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_language",
		Input: json.RawMessage(`{"lang_code":"kk"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if got := st.User("tg:1", 0).Lang; got != "kk" {
		t.Fatalf("Lang = %q, want kk", got)
	}
}

func TestSetLanguageAcceptsCodesOutsideCatalog(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_language",
		Input: json.RawMessage(`{"lang_code":"TR"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if got := st.User("tg:1", 0).Lang; got != "tr" {
		t.Fatalf("Lang = %q, want tr (lowercased, kept even though we have no tr catalog)", got)
	}
}

func TestSetLanguageRequiresCode(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_language",
		Input: json.RawMessage(`{}`)})
	if !res.IsError {
		t.Fatal("expected an error for a missing lang_code")
	}
}

func TestSetLanguageNotAvailableInGroups(t *testing.T) {
	if groupToolAllowed("set_language") {
		t.Fatal("set_language changes a single person's record (tc.handle) — it shouldn't be offered as a group tool")
	}
}
