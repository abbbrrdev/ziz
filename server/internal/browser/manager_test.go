package browser

import (
	"context"
	"testing"
	"time"
)

func TestManagerSessionLimitAndIdleExpiry(t *testing.T) {
	finished := make(chan struct{}, 1)
	m := NewManager(t.TempDir(), "", 1, func(ctx context.Context, _ string, _ *Session, _ func(string), _ bool) (string, error) {
		<-ctx.Done()
		return "stopped", ctx.Err()
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	m.OnDone = func(Outcome) { finished <- struct{}{} }
	if _, err := m.Start(context.Background(), "tg:one", "", "first", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(context.Background(), "tg:two", "", "second", false); err == nil {
		t.Fatal("session limit was not enforced")
	}
	m.mu.Lock()
	base := m.now()
	m.mu.Unlock()
	m.Stop("tg:one")
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("cancelled browser task did not finish")
	}
	m.mu.Lock()
	m.now = func() time.Time { return base.Add(IdleTimeout + time.Second) }
	m.mu.Unlock()
	m.Sweep()
	if m.Session("tg:one") != nil {
		t.Fatal("idle browser session was not closed")
	}
}

func TestManagerOneShotBookingApproval(t *testing.T) {
	completed := make(chan Outcome, 2)
	ranApproved := make(chan bool, 2)
	m := NewManager(t.TempDir(), "", 1, func(_ context.Context, _ string, _ *Session, _ func(string), approved bool) (string, error) {
		ranApproved <- approved
		if !approved {
			return "", &IrreversibleBlockedError{Label: "забронировать"}
		}
		return "done", nil
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	m.OnDone = func(o Outcome) { completed <- o }
	if _, err := m.Start(context.Background(), "tg:1", "task-1", "book", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("initial browser run did not finish")
	}
	if !m.Confirm("tg:1", "task-1") {
		t.Fatal("pending approval missing")
	}
	if _, err := m.Start(context.Background(), "tg:1", "task-1", "submit", true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("approved browser run did not finish")
	}
	<-ranApproved
	if !<-ranApproved {
		t.Fatal("approved action did not reach the runner")
	}
	if m.Confirm("tg:1", "task-1") {
		t.Fatal("approval was reusable")
	}
}
