package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/task"
)

func TestTickFollowupQuietHoursReschedulesTo9AM(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "привет"} // must never be called
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 23, 0, 0, 0, a.cfg.Location) // 23:00, quiet hours
	a.clock = func() time.Time { return now }

	f, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("must stay silent during quiet hours, got %v", got)
	}
	got, err := tasks.Get(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 13, 9, 0, 0, 0, a.cfg.Location)
	if !got.NextCheck.Equal(want) {
		t.Fatalf("NextCheck = %v, want %v", got.NextCheck, want)
	}
	if got.Attempts != 0 {
		t.Fatalf("quiet hours must not consume an attempt, got %d", got.Attempts)
	}
}

func TestTickFollowupDailyLimitBlocksSend(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "привет"} // must never be called
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location) // daytime, not quiet
	a.clock = func() time.Time { return now }
	today := now.Format(time.DateOnly)
	for i := 0; i < a.cfg.ProactiveMaxDay; i++ {
		if err := a.store.MarkProactiveSent("tg:1", today); err != nil {
			t.Fatal(err)
		}
	}

	f, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("daily limit should block the send, got %v", got)
	}
	got, err := tasks.Get(f.ID)
	if err != nil || got.Attempts != 0 || !got.NextCheck.After(now) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestTickFollowupOptOutBlocksSend(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "привет"} // must never be called
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }
	if err := a.store.SetProactive("tg:1", false); err != nil {
		t.Fatal(err)
	}

	if _, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 2); err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("opted-out handle must not be messaged, got %v", got)
	}
}

func TestTickFollowupSendsOnceThenCloses(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Ты хотел в кино — найти сеансы?"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }

	f, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Ты хотел в кино — найти сеансы?" {
		t.Fatalf("sent = %v", got)
	}
	tk, err := tasks.Get(f.ID)
	if err != nil || tk.Status != task.StatusDone {
		t.Fatalf("followup should close after speaking up: %+v err=%v", tk, err)
	}
	if u := a.store.User("tg:1", 0); !u.ProactiveEnabled() {
		t.Fatal("sanity: still enabled")
	}

	// a second tick at the same instant must not re-send (it's done now)
	a.tickTasks(context.Background(), d)
	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 1 {
		t.Fatalf("must not fire twice: %v", got)
	}
}

func TestTickFollowupBacksOffWhenSilent(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: ""}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }

	f, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("an empty reply must not be sent: %v", got)
	}
	tk, err := tasks.Get(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Status != task.StatusActive || tk.Attempts != 1 {
		t.Fatalf("should back off, not close: %+v", tk)
	}
	if want := now.Add(2 * time.Hour); !tk.NextCheck.Equal(want) {
		t.Fatalf("NextCheck = %v, want %v (2h backoff on first attempt)", tk.NextCheck, want)
	}
}

func TestTickFollowupDropsAfterMaxAttempts(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: ""}
	a, _, tasks, d, _ := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }

	f, err := tasks.CreateFollowup("tg:1", "кино на выходных", "", now.Add(-time.Minute), 1)
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	tk, err := tasks.Get(f.ID)
	if err != nil || tk.Status != task.StatusCancelled {
		t.Fatalf("should give up after max_attempts=1: %+v err=%v", tk, err)
	}
}

func TestWatchOutreachCreatesFollowupForUnlinkedStaleThread(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "x"}
	a, _, tasks, d, _ := newTaskTestApp(t, llm)
	wa := &fakeSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", time.Millisecond, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc

	if _, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond) // past the 1ms staleness timeout

	a.tickOutreach(context.Background(), d)

	followups := tasks.ListFollowups("tg:1")
	if len(followups) != 1 || !followups[0].IsFollowup() {
		t.Fatalf("expected one followup created for the stale thread: %+v", followups)
	}
	if len(followups[0].Links) != 1 || followups[0].Links[0].Kind != task.LinkOutreach {
		t.Fatalf("followup should be linked to the stale thread: %+v", followups[0])
	}
}

func TestWatchOutreachAdvancesLinkedDealInsteadOfCreatingFollowup(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Хинкальная молчит — позвонить им?"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	wa := &fakeSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", time.Millisecond, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc

	tk, err := tasks.Create("tg:1", "Забронировать стол", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	th, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.AddLink(tk.ID, task.LinkOutreach, th.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	a.tickOutreach(context.Background(), d)

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Хинкальная молчит — позвонить им?" {
		t.Fatalf("sent = %v", got)
	}
	if len(tasks.ListFollowups("tg:1")) != 0 {
		t.Fatal("a thread already linked to a deal should not spawn a separate followup")
	}
}
