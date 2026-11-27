package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/task"
)

func newTestTasks(t *testing.T) *task.Store {
	t.Helper()
	st, err := task.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestTaskToolsWithoutTasksConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"task_create", "task_update", "task_list", "task_get", "task_cancel", "task_done"} {
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name,
				Input: json.RawMessage(`{"goal":"x","id":"x","summary":"x"}`)})
		if !res.IsError || !strings.Contains(res.Content, "set up") {
			t.Fatalf("%s without tasks configured = %+v", name, res)
		}
	}
}

func TestTaskCreateAndGet(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	created := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "task_create",
		Input: json.RawMessage(`{"goal":"Найти барбера на субботу","plan":["найти место","написать"]}`)})
	if created.IsError {
		t.Fatalf("%+v", created)
	}
	var out struct {
		ID string
	}
	json.Unmarshal([]byte(created.Content), &out)
	if out.ID == "" {
		t.Fatalf("no id: %s", created.Content)
	}

	got := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "task_get",
		Input: json.RawMessage(`{"id":"` + out.ID + `"}`)})
	if got.IsError || !strings.Contains(got.Content, "найти место") {
		t.Fatalf("%+v", got)
	}

	// another handle must not be able to read it
	other := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()}, claude.Block{
		Type: "tool_use", ID: "z", Name: "task_get", Input: json.RawMessage(`{"id":"` + out.ID + `"}`)})
	if !other.IsError {
		t.Fatal("task_get from another handle should fail")
	}
}

func TestTaskUpdatePartialFields(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	created := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "task_create",
		Input: json.RawMessage(`{"goal":"Ужин"}`)})
	var out struct{ ID string }
	json.Unmarshal([]byte(created.Content), &out)

	upd1 := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "task_update",
		Input: json.RawMessage(`{"id":"` + out.ID + `","waiting":"ответ заведения","status":"waiting_external"}`)})
	if upd1.IsError || !strings.Contains(upd1.Content, "ответ заведения") {
		t.Fatalf("%+v", upd1)
	}

	// a follow-up update that only adds a note must not wipe out "waiting"
	upd2 := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "z", Name: "task_update",
		Input: json.RawMessage(`{"id":"` + out.ID + `","note":"написал ещё раз"}`)})
	if upd2.IsError || !strings.Contains(upd2.Content, "ответ заведения") || !strings.Contains(upd2.Content, "написал ещё раз") {
		t.Fatalf("waiting should be preserved and the note added: %+v", upd2)
	}
}

func TestTaskCancelClosesLinkedOutreachThread(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	created := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "task_create",
		Input: json.RawMessage(`{"goal":"Барбер"}`)})
	var out struct{ ID string }
	json.Unmarshal([]byte(created.Content), &out)

	th, err := svc.Start(context.Background(), "tg:1", "Барбершоп", "+77011112233", "запись", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.tasks.AddLink(out.ID, task.LinkOutreach, th.ID); err != nil {
		t.Fatal(err)
	}

	cancelRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "task_cancel",
		Input: json.RawMessage(`{"id":"` + out.ID + `"}`)})
	if cancelRes.IsError || !strings.Contains(cancelRes.Content, `"closed_threads":1`) {
		t.Fatalf("%+v", cancelRes)
	}
	if len(svc.Active("tg:1")) != 0 {
		t.Fatal("the linked thread should have been closed")
	}
}

func TestAdvanceSilentWhenReplyEmpty(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: ""}}},
	}}
	a, st := newTestAgent(t, llm)
	a.SetTasks(newTestTasks(t))
	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	reply, err := a.Advance(context.Background(), tk.ID, "дело без изменений")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "" {
		t.Fatalf("expected a silent advance, got %q", reply)
	}
	if u := st.User("tg:1", 0); len(u.History) != 0 {
		t.Fatalf("a silent advance should not touch history: %+v", u.History)
	}
}

func TestAdvanceSendsAndRecordsWhenReplyNonEmpty(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Записал на 15:00, нужно твоё подтверждение?"}}},
	}}
	a, st := newTestAgent(t, llm)
	a.SetTasks(newTestTasks(t))
	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	reply, err := a.Advance(context.Background(), tk.ID, "барбер ответил")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Записал на 15:00, нужно твоё подтверждение?" {
		t.Fatalf("got %q", reply)
	}
	u := st.User("tg:1", 0)
	if len(u.History) != 2 || u.History[1].Text != reply {
		t.Fatalf("history = %+v", u.History)
	}
}

func TestAdvanceTerminalTaskIsNoop(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{}) // no responses queued: a call to the LLM would panic
	a.SetTasks(newTestTasks(t))
	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.tasks.Done(tk.ID, "готово"); err != nil {
		t.Fatal(err)
	}

	reply, err := a.Advance(context.Background(), tk.ID, "что-то случилось")
	if err != nil || reply != "" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestAdvanceUnknownTask(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	if _, err := a.Advance(context.Background(), "nope", "x"); err == nil {
		t.Fatal("expected an error for an unknown task id")
	}
}

func TestContactBusinessLinksToTaskViaExplicitParam(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	// contact_business is pending-gated (docs/security-audit-2026-11.md
	// #9); this test is about task-linking, not the gate itself (see
	// confirm_test.go), so auto-approve to still exercise the real link.
	a.SetConfirmGate(autoApproveGate{a})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "contact_business",
		Input: json.RawMessage(`{"business":"Барбершоп","phone":"+77011112233","purpose":"запись","message":"Здравствуйте","task_id":"` + tk.ID + `"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	got, err := a.tasks.Get(tk.ID)
	if err != nil || len(got.Links) != 1 || got.Links[0].Kind != task.LinkOutreach {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestContactBusinessLinksToTaskImplicitlyDuringAdvance(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c1", Name: "contact_business", Input: json.RawMessage(
			`{"business":"Барбершоп","phone":"+77011112233","purpose":"запись","message":"Здравствуйте"}`)}}}, // no task_id!
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: ""}}},
	}}
	a, _ := newTestAgent(t, llm)
	a.SetTasks(newTestTasks(t))
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	// contact_business is pending-gated; auto-approve so the implicit
	// tc.taskID (threaded through Propose/RunConfirmedTool) still links.
	a.SetConfirmGate(autoApproveGate{a})

	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Advance(context.Background(), tk.ID, "начни искать"); err != nil {
		t.Fatal(err)
	}
	got, err := a.tasks.Get(tk.ID)
	if err != nil || len(got.Links) != 1 || got.Links[0].Kind != task.LinkOutreach {
		t.Fatalf("expected the outreach thread to auto-link via tc.taskID during Advance: got=%+v err=%v", got, err)
	}
}

func TestCallBusinessLinksToTask(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	var gotReq CallRequest
	a.SetCaller(func(_ context.Context, _ string, r CallRequest) (string, error) {
		gotReq = r
		return r.Phone, nil
	})
	// call_business is pending-gated; this test is about task-linking, not
	// the gate itself, so auto-approve to still exercise the real call.
	a.SetConfirmGate(autoApproveGate{a})
	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "call_business",
		Input: json.RawMessage(`{"business":"Барбершоп","phone":"+77011112233","purpose":"запись","task_id":"` + tk.ID + `"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if gotReq.TaskID != tk.ID {
		t.Fatalf("CallRequest.TaskID = %q, want %q", gotReq.TaskID, tk.ID)
	}
	got, err := a.tasks.Get(tk.ID)
	if err != nil || len(got.Links) != 1 || got.Links[0].Kind != task.LinkCall {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestSetReminderLinksAndCancelRemovesIt(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	tk, err := a.tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_reminder",
		Input: json.RawMessage(`{"at":"2026-11-04 09:00","text":"напоминание","task_id":"` + tk.ID + `"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if len(st.PendingReminders("tg:1")) != 1 {
		t.Fatal("reminder should have been created")
	}

	cancelRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "task_cancel",
		Input: json.RawMessage(`{"id":"` + tk.ID + `"}`)})
	if cancelRes.IsError || !strings.Contains(cancelRes.Content, `"cancelled_reminders":1`) {
		t.Fatalf("%+v", cancelRes)
	}
	if len(st.PendingReminders("tg:1")) != 0 {
		t.Fatal("the linked reminder should have been cancelled")
	}
}

func TestTrackFollowupToolsWithoutTasksConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"track_followup", "list_followups", "close_followup", "set_proactive"} {
		input := `{"what":"x","check_at":"2026-11-04 09:00","id":"x","status":"done","on":true}`
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name, Input: json.RawMessage(input)})
		if name == "set_proactive" {
			continue // doesn't need a.tasks at all, just the store
		}
		if !res.IsError || !strings.Contains(res.Content, "set up") {
			t.Fatalf("%s without tasks configured = %+v", name, res)
		}
	}
}

func TestTrackFollowupAndClose(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	created := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "track_followup",
		Input: json.RawMessage(`{"what":"напомнить про кино","why":"сказал в четверг про выходные","check_at":"2026-11-06 14:00"}`)})
	if created.IsError {
		t.Fatalf("%+v", created)
	}
	var out struct{ ID string }
	json.Unmarshal([]byte(created.Content), &out)
	if out.ID == "" {
		t.Fatalf("no id: %s", created.Content)
	}

	got, err := a.tasks.Get(out.ID)
	if err != nil || !got.IsFollowup() || got.MaxAttempts != 2 {
		t.Fatalf("got=%+v err=%v", got, err)
	}

	listRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "list_followups", Input: json.RawMessage(`{}`)})
	if listRes.IsError || !strings.Contains(listRes.Content, "напомнить про кино") {
		t.Fatalf("%+v", listRes)
	}

	closeRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "z", Name: "close_followup",
		Input: json.RawMessage(`{"id":"` + out.ID + `","status":"done"}`)})
	if closeRes.IsError || !strings.Contains(closeRes.Content, "done") {
		t.Fatalf("%+v", closeRes)
	}
}

func TestTrackFollowupDoesNotAppearInActiveTasksBlock(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}},
	}}
	a, _ := newTestAgent(t, llm)
	a.SetTasks(newTestTasks(t))
	if _, err := a.tasks.CreateFollowup("tg:1", "напомнить про кино", "", time.Date(2026, 11, 6, 14, 0, 0, 0, a.loc), 2); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Handle(context.Background(), "tg:1", "привет"); err != nil {
		t.Fatal(err)
	}
	sys := sysText(llm.reqs[0].System)
	if strings.Contains(sys, "напомнить про кино") {
		t.Fatalf("a followup must stay invisible in the active-tasks block:\n%s", sys)
	}
}

func TestSetProactive(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "set_proactive", Input: json.RawMessage(`{"on":false}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if st.User("tg:1", 0).ProactiveEnabled() {
		t.Fatal("should be off")
	}
}

func TestAdvanceNoteDiffersByKind(t *testing.T) {
	deal := task.Task{ID: "d1", Goal: "Барбер"}
	followup := task.Task{ID: "f1", Goal: "Кино", Kind: task.KindFollowup}

	dealNote := advanceNote(deal, "событие")
	if !strings.Contains(dealNote, "Дело #d1") || !strings.Contains(dealNote, "task_update") {
		t.Fatalf("deal note = %q", dealNote)
	}
	followupNote := advanceNote(followup, "событие")
	if !strings.Contains(followupNote, "Проверка:") || strings.Contains(followupNote, "Дело #") {
		t.Fatalf("followup note = %q", followupNote)
	}
}

func TestSystemPromptIncludesActiveTasks(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}},
	}}
	a, _ := newTestAgent(t, llm)
	a.SetTasks(newTestTasks(t))
	if _, err := a.tasks.Create("tg:1", "Найти барбера", []task.Step{{Text: "написать заведению"}}, time.Time{}); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Handle(context.Background(), "tg:1", "привет"); err != nil {
		t.Fatal(err)
	}
	sys := sysText(llm.reqs[0].System)
	if !strings.Contains(sys, "Active tasks") || !strings.Contains(sys, "Найти барбера") || !strings.Contains(sys, "написать заведению") {
		t.Fatalf("system prompt missing the active tasks block:\n%s", sys)
	}
}
