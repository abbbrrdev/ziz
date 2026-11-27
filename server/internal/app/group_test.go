package app

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

type fakeGroupChannel struct {
	mu      sync.Mutex
	replies []string
	leaves  int
	caps    group.Capabilities
}

func (c *fakeGroupChannel) Reply(_ context.Context, _ group.Message, text, replyTo string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.replies = append(c.replies, replyTo+"|"+text)
	return nil
}
func (*fakeGroupChannel) DirectMessage(context.Context, group.Author, string) error { return nil }
func (*fakeGroupChannel) CreatePoll(context.Context, group.Message, string, []string, bool) (string, error) {
	return "native", nil
}
func (*fakeGroupChannel) ClosePoll(context.Context, group.Message, string) error { return nil }
func (c *fakeGroupChannel) Leave(context.Context, group.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leaves++
	return nil
}
func (c *fakeGroupChannel) Capabilities() group.Capabilities { return c.caps }
func (c *fakeGroupChannel) snapshot() ([]string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.replies...), c.leaves
}

func newGroupTestManager(t *testing.T, mode string) (*groupManager, *fakeGroupChannel, *stubLLM, context.CancelFunc) {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Almaty")
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	llm := &stubLLM{text: "Понял, смотрю"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{Groups: mode, GroupAllow: map[string]bool{"tgg:1": true}, GroupMaxDay: 100, Location: loc}, log: log, store: st, agent: ag, groups: gs}
	ctx, cancel := context.WithCancel(context.Background())
	d := &dispatcher{ctx: ctx, a: a, queues: map[string]chan dispatchMsg{}, wg: &sync.WaitGroup{}}
	m := newGroupManager(a, d)
	a.groupManager = m
	ag.SetGroupActions(m)
	ch := &fakeGroupChannel{}
	m.AddChannel("telegram", ch)
	return m, ch, llm, cancel
}

func TestGroupIgnoresUnaddressedMessages(t *testing.T) {
	m, ch, llm, cancel := newGroupTestManager(t, "live")
	defer cancel()
	m.Incoming(group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "обычный разговор"})
	time.Sleep(80 * time.Millisecond)
	if got, _ := ch.snapshot(); len(got) != 0 {
		t.Fatalf("reply to ordinary text: %v", got)
	}
	if len(llm.reqs) != 0 {
		t.Fatal("ordinary text reached model")
	}
}

func TestGroupRepliesOnlyWhenAddressedAndTextPollCountsLastVote(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "Ziz, куда?", AddressedToZiz: true, ReplyTo: "44"}
	m.Incoming(msg)
	got, _ := waitForGroupReplies(t, ch, 1)
	if got[0] != "44|Понял, смотрю" {
		t.Fatalf("replies = %v", got)
	}
	ch.caps.NativePolls = false
	p, err := m.CreatePoll(context.Background(), msg, "Куда?", []string{"Кино", "Ужин"}, false)
	if err != nil {
		t.Fatal(err)
	}
	m.Incoming(group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Бек"}, Text: "1"})
	m.Incoming(group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Бек"}, Text: "Ziz, 2"})
	_, result, err := m.store.Close(p.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Voters != 1 || result.Votes[0] != 0 || result.Votes[1] != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestGroupTestModeWarnsAndLeavesOnce(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "test")
	defer cancel()
	msg := group.Message{Channel: "telegram", GroupID: "tgg:unapproved", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "Ziz, привет", AddressedToZiz: true}
	m.Incoming(msg)
	_, leaves := waitForGroupReplies(t, ch, 1)
	if leaves != 1 {
		t.Fatalf("leaves = %d", leaves)
	}
	m.Incoming(msg)
	time.Sleep(80 * time.Millisecond)
	got, leaves := ch.snapshot()
	if len(got) != 1 || leaves != 1 {
		t.Fatalf("notice=%v leaves=%d", got, leaves)
	}
}

func TestGroupRoutesDelayedReplyBackToGroup(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	if err := m.Send(context.Background(), "tgg:1", "Напоминание группе"); err != nil {
		t.Fatal(err)
	}
	got, _ := ch.snapshot()
	if len(got) != 1 || got[0] != "|Напоминание группе" {
		t.Fatalf("sent = %v", got)
	}
}

func TestGroupHistoryNeedsExplicitConsentAndForgetDeletesIt(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	history, err := grouphistory.Open(t.TempDir(), []byte("01234567890123456789012345678901"), 48)
	if err != nil {
		t.Fatal(err)
	}
	m.history = history
	m.a.agent.SetGroupHistory(history)
	ordinary := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "обычный разговор"}
	m.Incoming(ordinary)
	if entries, enabled, err := history.Messages("tgg:1", time.Time{}); err != nil || enabled || len(entries) != 0 {
		t.Fatalf("history before consent = %#v, %v, %v", entries, enabled, err)
	}

	enable := ordinary
	enable.Text, enable.AddressedToZiz = "Ziz, запоминай этот чат для сводок", true
	m.Incoming(enable)
	got, _ := waitForGroupReplies(t, ch, 1)
	if got[0] != "|Я буду помнить переписку этого чата 48 часов для сводок. Выключить: «Ziz, забудь чат»." {
		t.Fatalf("consent notice = %q", got)
	}
	m.Incoming(ordinary)
	entries, enabled, err := history.Messages("tgg:1", time.Time{})
	if err != nil || !enabled || len(entries) != 1 || entries[0].Text != "обычный разговор" {
		t.Fatalf("history after consent = %#v, %v, %v", entries, enabled, err)
	}

	forget := ordinary
	forget.Text, forget.AddressedToZiz = "Ziz, забудь чат", true
	m.Incoming(forget)
	got, _ = waitForGroupReplies(t, ch, 2)
	if got[1] != "|Забыл этот чат — история удалена." {
		t.Fatalf("forget notice = %q", got)
	}
	if entries, enabled, err := history.Messages("tgg:1", time.Time{}); err != nil || enabled || len(entries) != 0 {
		t.Fatalf("history after forget = %#v, %v, %v", entries, enabled, err)
	}
}

func waitForGroupReplies(t *testing.T, ch *fakeGroupChannel, n int) ([]string, int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if replies, leaves := ch.snapshot(); len(replies) >= n {
			return replies, leaves
		}
		time.Sleep(15 * time.Millisecond)
	}
	replies, leaves := ch.snapshot()
	t.Fatalf("timed out: replies=%v leaves=%d", replies, leaves)
	return nil, 0
}
