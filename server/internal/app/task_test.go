package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/voice"
	"github.com/rauan/ziz/internal/weather"
)

// taskScriptedLLM answers the task-advance ("[Дело #...]") prompt with a
// fixed reply and anything else (the ordinary chat loop) with another,
// recording every request it saw.
type taskScriptedLLM struct {
	mu        sync.Mutex
	advanceTo string // reply to "[Дело #" prompts
	chatReply string
	reqs      []claude.Request
}

func (l *taskScriptedLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	l.mu.Lock()
	l.reqs = append(l.reqs, r)
	l.mu.Unlock()
	text := r.Messages[len(r.Messages)-1].Content[0].Text
	reply := l.chatReply
	if strings.Contains(text, "[Дело #") || strings.Contains(text, "[Проверка:") {
		reply = l.advanceTo
	}
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: reply}}}, nil
}

func newTaskTestApp(t *testing.T, llm agent.LLM) (*app, *agent.Agent, *task.Store, *dispatcher, *fakeSender) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	tasks, err := task.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	ag.SetTasks(tasks)
	a := &app{cfg: &config.Config{Location: loc, AllowedHandles: map[string]bool{}, ProactiveMaxDay: 3}, log: log, store: st, agent: ag, tasks: tasks}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}
	return a, ag, tasks, d, sender
}

func TestAdvanceTaskSendsNonEmptyReply(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Записал на 15:00, подходит?"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	tk, err := tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	a.advanceTask(context.Background(), d, tk.ID, "барбер ответил")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Записал на 15:00, подходит?" {
		t.Fatalf("sent = %v", got)
	}
}

func TestAdvanceTaskSilentWhenEmpty(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: ""}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	tk, err := tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	a.advanceTask(context.Background(), d, tk.ID, "ничего нового")

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("expected nothing sent, got %v", got)
	}
}

func TestIncomingRoutesLinkedOutreachReplyToAdvance(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Подтвердили на 19:00, напомнить?"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	wa := &fakeSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc
	a.agent.SetOutreach(svc)

	tk, err := tasks.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	th, err := svc.Start(context.Background(), "tg:1", "Барбершоп", "+77011112233", "запись", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.AddLink(tk.ID, task.LinkOutreach, th.ID); err != nil {
		t.Fatal(err)
	}

	a.incoming(d, router{}, "wa:77713061616@s.whatsapp.net", "Да, есть место на 19:00", "+77713061616")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Подтвердили на 19:00, напомнить?" {
		t.Fatalf("sent = %v", got)
	}
}

func TestIncomingFallsBackWhenOutreachNotLinkedToTask(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "Передал тебе ответ заведения"}
	a, _, _, d, sender := newTaskTestApp(t, llm)
	wa := &fakeSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc
	a.agent.SetOutreach(svc)

	if _, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте"); err != nil {
		t.Fatal(err)
	}

	a.incoming(d, router{}, "wa:77713061616@s.whatsapp.net", "Есть места", "+77713061616")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Передал тебе ответ заведения" {
		t.Fatalf("a booking with no linked task should go through the normal dispatch/Handle path: %v", got)
	}
}

func TestWatchTasksAdvancesDueAndOverdue(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: ""}
	a, _, tasks, d, _ := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }

	due, err := tasks.Create("tg:1", "Проверить билеты", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Update(due.ID, func(x *task.Task) { x.NextCheck = now.Add(-time.Minute) }); err != nil {
		t.Fatal(err)
	}
	overdue, err := tasks.Create("tg:1", "Забронировать стол", nil, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	gotDue, err := tasks.Get(due.ID)
	if err != nil || !gotDue.NextCheck.IsZero() {
		t.Fatalf("NextCheck should be cleared after firing: %+v err=%v", gotDue, err)
	}
	gotOverdue, err := tasks.Get(overdue.ID)
	if err != nil || !gotOverdue.DeadlineNotified {
		t.Fatalf("DeadlineNotified should be set after firing: %+v err=%v", gotOverdue, err)
	}

	// a second tick must not re-fire the overdue nudge
	a.tickTasks(context.Background(), d)
	if len(tasks.Overdue(now)) != 0 {
		t.Fatal("overdue nudge must only fire once")
	}
}

func TestTickTasksRoutesCallMeToTickCallMe(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Звонки сейчас недоступны"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 13, 7, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }
	if _, err := tasks.CreateCallMe("tg:1", "разбудить", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}

	a.tickTasks(context.Background(), d)

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Звонки сейчас недоступны" {
		t.Fatalf("sent = %v", got)
	}
}

func TestTickCallMeNoPhoneSaved(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Нужен номер"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	a.calls = &voice.Service{} // non-nil: the phone check must fail before Start is ever called
	tk, err := tasks.CreateCallMe("tg:1", "разбудить", a.now())
	if err != nil {
		t.Fatal(err)
	}

	a.tickCallMe(context.Background(), d, tk, a.now())

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Нужен номер" {
		t.Fatalf("sent = %v", got)
	}
}

func TestTickCallMeDailyLimitExceeded(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Лимит звонков на сегодня исчерпан"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)
	a.cfg.CallsUserMaxDay = 1
	a.calls = &voice.Service{}
	if _, err := a.store.SetPhone("tg:1", "+77011234567"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.MarkCallSent("tg:1", a.now().In(a.cfg.Location).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	tk, err := tasks.CreateCallMe("tg:1", "разбудить", a.now())
	if err != nil {
		t.Fatal(err)
	}

	a.tickCallMe(context.Background(), d, tk, a.now())

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Лимит звонков на сегодня исчерпан" {
		t.Fatalf("sent = %v", got)
	}
}

func TestOnIncomingCallKnownDispatchesNote(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "Как всё прошло, рассказывай!"}
	a, _, _, d, sender := newTaskTestApp(t, llm)

	a.onIncomingCall(d, voice.IncomingResult{Handle: "tg:1", Known: true, Duration: 90 * time.Second})

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Как всё прошло, рассказывай!" {
		t.Fatalf("sent = %v", got)
	}
}

func TestOnIncomingCallStrangerDoesNotDispatch(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "не должно вызываться"}
	a, _, _, d, sender := newTaskTestApp(t, llm)

	a.onIncomingCall(d, voice.IncomingResult{Known: false, From: "77011112233"})

	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("a stranger call has no chat to notify: %v", got)
	}
}
