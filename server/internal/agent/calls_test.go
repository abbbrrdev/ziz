package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/task"
)

func TestSetMyPhoneExplicit(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_my_phone",
		Input: json.RawMessage(`{"phone":"8 701 123-45-67"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	u := st.User("tg:1", 0)
	if u.Phone != "+77011234567" {
		t.Fatalf("phone = %q", u.Phone)
	}
}

func TestSetMyPhoneAutoFromWhatsAppHandle(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "wa:77011234567@s.whatsapp.net", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_my_phone",
		Input: json.RawMessage(`{}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if u := st.User("wa:77011234567@s.whatsapp.net", 0); u.Phone != "+77011234567" {
		t.Fatalf("phone = %q", u.Phone)
	}
}

func TestSetMyPhoneRequiresExplicitForTelegram(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_my_phone",
		Input: json.RawMessage(`{}`)})
	if !res.IsError {
		t.Fatal("a Telegram handle has no phone to guess — should fail without an explicit phone")
	}
}

func TestCallMeRequiresPhoneFirst(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "call_me",
		Input: json.RawMessage(`{"at":"2026-11-04 07:00","purpose":"разбудить"}`)})
	if !res.IsError {
		t.Fatal("call_me without a saved phone should fail")
	}
}

func TestCallMeCreatesCallMeTask(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	if _, err := st.SetPhone("tg:1", "+77011234567"); err != nil {
		t.Fatal(err)
	}
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "call_me",
		Input: json.RawMessage(`{"at":"2026-11-04 07:00","purpose":"разбудить и напомнить про рейс"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	var out struct{ ID string }
	if err := json.Unmarshal([]byte(res.Content), &out); err != nil || out.ID == "" {
		t.Fatalf("content = %q err = %v", res.Content, err)
	}
	got, err := a.tasks.Get(out.ID)
	if err != nil || got.Kind != task.KindCallMe || got.Goal != "разбудить и напомнить про рейс" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	// call_me tasks stay quiet, like followups — invisible to the "active tasks" prompt block.
	if active := a.tasks.Active("tg:1", 5); len(active) != 0 {
		t.Fatalf("Active must not return call_me tasks: %+v", active)
	}
}

func TestCallMeRejectsPastTime(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	if _, err := st.SetPhone("tg:1", "+77011234567"); err != nil {
		t.Fatal(err)
	}
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "call_me",
		Input: json.RawMessage(`{"at":"2026-11-01 07:00","purpose":"разбудить"}`)})
	if !res.IsError {
		t.Fatal("a time in the past should be rejected")
	}
}
