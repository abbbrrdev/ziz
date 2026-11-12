package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/task"
)

func newHoldAgent(t *testing.T) (*Agent, *task.Store) {
	t.Helper()
	a, st := newTestAgent(t, &scriptedLLM{})
	tasks, err := task.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetTasks(tasks)
	if _, err := st.SetPhone("tg:1", "+77770001122"); err != nil {
		t.Fatal(err)
	}
	return a, tasks
}

// TestHoldForMeCreatesDealAndCallsHook: the tool creates a hold deal with
// the fixed stage plan, passes its id to the HoldCaller, and reports the
// dialled target back to the model.
func TestHoldForMeCreatesDealAndCallsHook(t *testing.T) {
	a, tasks := newHoldAgent(t)
	var got HoldCallRequest
	a.SetHoldCaller(func(_ context.Context, owner string, req HoldCallRequest) (string, error) {
		if owner != "tg:1" {
			t.Fatalf("owner = %q", owner)
		}
		got = req
		return "+77012223344", nil
	})

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()},
		claude.Block{Type: "tool_use", ID: "h1", Name: "hold_for_me", Input: json.RawMessage(
			`{"business":"Kaspi","phone":"+77012223344","goal":"поговорить про блокировку карты","on_behalf_of":"Рауан"}`)})
	if res.IsError {
		t.Fatalf("hold_for_me failed: %+v", res)
	}
	if got.Business != "Kaspi" || got.Phone != "+77012223344" || got.OnBehalf != "Рауан" || got.TaskID == "" {
		t.Fatalf("hook got %+v", got)
	}
	deal, err := tasks.Get(got.TaskID)
	if err != nil || deal.Kind != task.KindHold || len(deal.Plan) != 4 || deal.Status != task.StatusActive {
		t.Fatalf("deal = %+v, %v", deal, err)
	}
	// hold deals show up among active deals (unlike followups/call_me)
	if active := tasks.Active("tg:1", 5); len(active) != 1 || active[0].ID != got.TaskID {
		t.Fatalf("active = %+v", active)
	}
	if !strings.Contains(res.Content, got.TaskID) {
		t.Fatalf("result must carry the task id: %s", res.Content)
	}
}

// TestHoldForMeCancelsDealWhenCallRefused: a refused call (limits, no
// number) must not leave a zombie hold deal behind.
func TestHoldForMeCancelsDealWhenCallRefused(t *testing.T) {
	a, tasks := newHoldAgent(t)
	a.SetHoldCaller(func(context.Context, string, HoldCallRequest) (string, error) {
		return "", errors.New("дневной лимит исчерпан")
	})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()},
		claude.Block{Type: "tool_use", ID: "h1", Name: "hold_for_me", Input: json.RawMessage(
			`{"business":"Kaspi","goal":"оператор"}`)})
	if !res.IsError || !strings.Contains(res.Content, "лимит") {
		t.Fatalf("res = %+v", res)
	}
	if active := tasks.Active("tg:1", 5); len(active) != 0 {
		t.Fatalf("refused call left an active deal: %+v", active)
	}
}

// TestHoldForMeNeedsSavedPhone: without set_my_phone there's nobody to
// connect the operator to — the tool must refuse before dialling anything.
func TestHoldForMeNeedsSavedPhone(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	tasks, err := task.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetTasks(tasks)
	called := false
	a.SetHoldCaller(func(context.Context, string, HoldCallRequest) (string, error) { called = true; return "x", nil })

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()},
		claude.Block{Type: "tool_use", ID: "h1", Name: "hold_for_me", Input: json.RawMessage(
			`{"business":"Kaspi","goal":"оператор"}`)})
	if !res.IsError || !strings.Contains(res.Content, "set_my_phone") {
		t.Fatalf("res = %+v", res)
	}
	if called {
		t.Fatal("must not dial without the person's number")
	}
	if list := tasks.List("tg:1"); len(list) != 0 {
		t.Fatalf("no deal should exist: %+v", list)
	}
}
