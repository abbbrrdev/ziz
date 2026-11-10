package browser

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestManagerSessionLimitAndIdleExpiry(t *testing.T) {
	finished := make(chan Outcome, 1)
	m := NewManager(t.TempDir(), "", 1, func(ctx context.Context, _ string, _ string, _ *Session, _ func(string), _ bool, _ string) (string, error) {
		<-ctx.Done()
		return "stopped", ctx.Err()
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	m.OnDone = func(o Outcome) { finished <- o }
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
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		busy := m.busy["tg:one"]
		m.mu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelled browser task did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.mu.Lock()
	m.now = func() time.Time { return base.Add(IdleTimeout + time.Second) }
	m.mu.Unlock()
	m.Sweep()
	if m.Session("tg:one") != nil {
		t.Fatal("idle browser session was not closed")
	}
	select {
	case o := <-finished:
		t.Fatalf("explicit stop must not report cancellation as task failure: %+v", o)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestManagerReturnsActiveSessionInsteadOfReplacingIt(t *testing.T) {
	ran := make(chan string, 2)
	m := NewManager(t.TempDir(), "", 1, func(ctx context.Context, instruction string, _ string, _ *Session, _ func(string), _ bool, _ string) (string, error) {
		ran <- instruction
		<-ctx.Done()
		return "", ctx.Err()
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	first, err := m.Start(context.Background(), "tg:1", "", "first", false)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-ran:
		if got != "first" {
			t.Fatalf("runner instruction = %q, want first", got)
		}
	case <-time.After(time.Second):
		t.Fatal("first browser task did not start")
	}
	second, err := m.Start(context.Background(), "tg:1", "", "second", false)
	var active *AlreadyRunningError
	if !errors.As(err, &active) || second != first || active.SessionID != first {
		t.Fatalf("duplicate Start = %q, %v", second, err)
	}
	select {
	case got := <-ran:
		t.Fatalf("duplicate task reached runner: %q", got)
	case <-time.After(50 * time.Millisecond):
	}
	m.Stop("tg:1")
	m.Close()
}

func TestManagerOpensSiteBeforeRunner(t *testing.T) {
	var order []string
	var opened string
	completed := make(chan Outcome, 1)
	m := NewManager(t.TempDir(), "", 1, func(_ context.Context, _ string, _ string, _ *Session, _ func(string), _ bool, _ string) (string, error) {
		order = append(order, "runner")
		return "done", nil
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	m.OpenURL = func(_ context.Context, _ *Session, site string) error {
		opened = site
		order = append(order, "navigate")
		return nil
	}
	m.OnDone = func(o Outcome) { completed <- o }
	if _, err := m.StartAt(context.Background(), "tg:1", "", "выбери сеанс", "https://kino.kz", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("browser task did not finish")
	}
	if got := fmt.Sprint(order); got != "[navigate runner]" {
		t.Fatalf("order = %s", got)
	}
	if opened != "https://kino.kz" {
		t.Fatalf("site = %q", opened)
	}
}

func TestManagerPassesKnownEmailOnlyForTaskOwner(t *testing.T) {
	gotEmail := make(chan string, 1)
	gotSite := make(chan string, 1)
	completed := make(chan Outcome, 1)
	m := NewManager(t.TempDir(), "", 1, func(_ context.Context, _ string, site string, _ *Session, _ func(string), _ bool, email string) (string, error) {
		gotSite <- site
		gotEmail <- email
		return "done", nil
	})
	m.KnownEmail = func(owner string) string {
		if owner != "tg:1" {
			t.Errorf("email requested for %q", owner)
		}
		return "me@example.com"
	}
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return &Session{}, nil }
	m.OpenURL = func(context.Context, *Session, string) error { return nil }
	m.OnDone = func(o Outcome) { completed <- o }
	if _, err := m.StartAt(context.Background(), "tg:1", "", "войти", "https://kino.kz", false); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-gotEmail:
		if got != "me@example.com" {
			t.Fatalf("email = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not receive known email")
	}
	if got := <-gotSite; got != "https://kino.kz" {
		t.Fatalf("site = %q", got)
	}
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("task did not complete")
	}
}

func TestManagerOneShotBookingApproval(t *testing.T) {
	completed := make(chan Outcome, 2)
	ranApproved := make(chan bool, 2)
	m := NewManager(t.TempDir(), "", 1, func(_ context.Context, _ string, _ string, _ *Session, _ func(string), approved bool, _ string) (string, error) {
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

func TestManagerStartsSessionInBackground(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	deadline := make(chan time.Time, 1)
	completed := make(chan Outcome, 1)
	m := NewManager(t.TempDir(), "", 1, func(context.Context, string, string, *Session, func(string), bool, string) (string, error) {
		return "done", nil
	})
	m.StartSession = func(ctx context.Context, _, _, _ string) (*Session, error) {
		if d, ok := ctx.Deadline(); ok {
			deadline <- d
		} else {
			t.Error("startup context has no deadline")
		}
		close(started)
		<-release
		return &Session{}, nil
	}
	m.OnDone = func(o Outcome) { completed <- o }
	before := time.Now()
	id, err := m.Start(context.Background(), "tg:1", "", "open site", false)
	if err != nil || id == "" {
		t.Fatalf("Start = %q, %v", id, err)
	}
	if elapsed := time.Since(before); elapsed > 100*time.Millisecond {
		t.Fatalf("Start waited for session startup: %v", elapsed)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background session startup did not begin")
	}
	select {
	case d := <-deadline:
		left := time.Until(d)
		if left < startupTimeout-time.Second || left > startupTimeout+time.Second {
			t.Fatalf("startup deadline has %v left, want about %v", left, startupTimeout)
		}
	default:
		t.Fatal("startup deadline was not supplied")
	}
	close(release)
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("background task did not complete")
	}
}

func TestManagerReportsStartupFailureAsOutcome(t *testing.T) {
	launchErr := errors.New("browser: Chrome завершился до запуска DevTools (код 17)")
	completed := make(chan Outcome, 1)
	logged := make(chan error, 1)
	m := NewManager(t.TempDir(), "", 1, func(context.Context, string, string, *Session, func(string), bool, string) (string, error) {
		return "", errors.New("runner started after a launch failure")
	})
	m.StartSession = func(context.Context, string, string, string) (*Session, error) { return nil, launchErr }
	m.OnError = func(err error) { logged <- err }
	m.OnDone = func(o Outcome) { completed <- o }
	if _, err := m.Start(context.Background(), "tg:1", "task-1", "open site", false); err != nil {
		t.Fatalf("Start returned a background launch failure: %v", err)
	}
	select {
	case got := <-logged:
		if !errors.Is(got, launchErr) {
			t.Fatalf("logged error = %v, want %v", got, launchErr)
		}
	case <-time.After(time.Second):
		t.Fatal("launch failure was not logged")
	}
	select {
	case got := <-completed:
		if got.TaskID != "task-1" || !errors.Is(got.Err, launchErr) {
			t.Fatalf("outcome = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("launch failure was not sent to OnDone")
	}
}
