package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/store"
)

type fakeSender struct{ sent []string }

func (f *fakeSender) Send(_ context.Context, to, text string) error {
	f.sent = append(f.sent, to+"|"+text)
	return nil
}

type fakeComposer struct {
	text string
	err  error
	n    int
}

func (f *fakeComposer) Briefing(_ context.Context, handle string) (string, error) {
	f.n++
	return f.text, f.err
}

func newTestScheduler(t *testing.T) (*Scheduler, *store.Store, *fakeSender, *fakeComposer) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	sender := &fakeSender{}
	composer := &fakeComposer{text: "доброе утро ☀️"}
	s := &Scheduler{
		Store: st, Sender: sender,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Loc: loc, Briefing: composer,
	}
	return s, st, sender, composer
}

func TestTickSendsBriefingOnce(t *testing.T) {
	s, st, sender, _ := newTestScheduler(t)
	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 5, 8, 1, 0, 0, s.Loc)

	s.tick(context.Background(), now)
	if len(sender.sent) != 1 || sender.sent[0] != "u1|доброе утро ☀️" {
		t.Fatalf("sent: %v", sender.sent)
	}

	// Ticking again the same day must not resend.
	s.tick(context.Background(), now.Add(time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("resent same day: %v", sender.sent)
	}
}

func TestTickSkipsVeryLateBriefing(t *testing.T) {
	s, st, sender, composer := newTestScheduler(t)
	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	// Ziz was offline all day; by the time it's back it's long past 08:00.
	now := time.Date(2026, 11, 5, 20, 0, 0, 0, s.Loc)
	s.tick(context.Background(), now)
	if len(sender.sent) != 0 {
		t.Fatalf("should not send a half-day-late briefing: %v", sender.sent)
	}
	if composer.n != 0 {
		t.Fatalf("should not even compose it: n=%d", composer.n)
	}
	if u := st.User("u1", 0); u.BriefingSent == "" {
		t.Fatal("must still mark today as handled so it doesn't retry forever")
	}
}

// TestBriefingSenderOverridesSenderExactlyOnce is the regression test for a
// briefing going out twice (text + widget): when BriefingSender is set, the
// plain Sender must not be touched for briefings at all — exactly one Send,
// through BriefingSender.
func TestBriefingSenderOverridesSenderExactlyOnce(t *testing.T) {
	s, st, sender, _ := newTestScheduler(t)
	briefingOnly := &fakeSender{}
	s.BriefingSender = briefingOnly
	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 5, 8, 1, 0, 0, s.Loc)

	s.tick(context.Background(), now)
	if len(sender.sent) != 0 {
		t.Fatalf("plain Sender must not be used for briefings when BriefingSender is set: %v", sender.sent)
	}
	if len(briefingOnly.sent) != 1 || briefingOnly.sent[0] != "u1|доброе утро ☀️" {
		t.Fatalf("briefingOnly.sent = %v, want exactly one message", briefingOnly.sent)
	}
}

func TestTickRetriesOnSendFailure(t *testing.T) {
	s, st, _, composer := newTestScheduler(t)
	composer.err = errors.New("llm down")
	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 5, 8, 1, 0, 0, s.Loc)
	s.tick(context.Background(), now)
	if u := st.User("u1", 0); u.BriefingSent != "" {
		t.Fatal("a composer error must not be marked as sent, so it retries")
	}
}
