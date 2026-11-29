package app

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/voice"
)

type retryAttempt struct {
	request voice.FilteredRequest
	done    func(voice.Result)
}
type retryStarter struct{ attempts chan retryAttempt }

func (s *retryStarter) StartFiltered(_ context.Context, r voice.FilteredRequest, done func(voice.Result)) (string, error) {
	s.attempts <- retryAttempt{r, done}
	return "call", nil
}

type retryProgress struct {
	attempt int
	status  string
}

func receiveRetry[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for retry event")
		var zero T
		return zero
	}
}
func TestFilteredRetryNoAnswer(t *testing.T) {
	svc := &retryStarter{make(chan retryAttempt, 3)}
	progress := make(chan retryProgress, 3)
	finished := make(chan voice.Result, 2)
	beforeDial := func() error { return nil }
	req := voice.FilteredRequest{Owner: "tg:42", Phone: "+77001112233", Language: "ru", Booking: livecalls.Booking{Date: "2027-01-02", Time: "19:30", People: 4, Name: "Алия"}, BeforeDial: beforeDial}
	delay := 30 * time.Millisecond
	if err := startFilteredWithRetry(context.Background(), svc, req, func(a int, s string) { progress <- retryProgress{a, s} }, func(r voice.Result) { finished <- r }, delay); err != nil {
		t.Fatal(err)
	}
	first := receiveRetry(t, svc.attempts)
	first.request.Progress("connected")
	if got := receiveRetry(t, progress); got != (retryProgress{1, "connected"}) {
		t.Fatalf("first progress: %+v", got)
	}
	started := time.Now()
	first.done(voice.Result{Status: "no_answer"})
	if got := receiveRetry(t, progress); got != (retryProgress{1, "retry"}) {
		t.Fatalf("retry progress: %+v", got)
	}
	second := receiveRetry(t, svc.attempts)
	if time.Since(started) < delay {
		t.Fatal("retry started before delay")
	}
	if second.request.Owner != req.Owner || second.request.Phone != req.Phone || second.request.Booking != req.Booking || second.request.Language != req.Language || reflect.ValueOf(second.request.BeforeDial).Pointer() != reflect.ValueOf(beforeDial).Pointer() {
		t.Fatalf("request changed on retry: %+v", second.request)
	}
	second.request.Progress("connected")
	if got := receiveRetry(t, progress); got != (retryProgress{2, "connected"}) {
		t.Fatalf("second progress: %+v", got)
	}
	second.done(voice.Result{Status: "no_answer", Summary: "final"})
	if got := receiveRetry(t, finished); got.Status != "no_answer" || got.Summary != "final" {
		t.Fatalf("final result: %+v", got)
	}
	select {
	case <-svc.attempts:
		t.Fatal("unexpected third attempt")
	case <-finished:
		t.Fatal("unexpected second final result")
	case <-time.After(2 * delay):
	}
}
func TestFilteredRetryTerminalStatuses(t *testing.T) {
	for _, status := range []string{"failed", "declined"} {
		t.Run(status, func(t *testing.T) {
			svc := &retryStarter{make(chan retryAttempt, 2)}
			finished := make(chan voice.Result, 1)
			progress := make(chan retryProgress, 1)
			if err := startFilteredWithRetry(context.Background(), svc, voice.FilteredRequest{}, func(a int, s string) { progress <- retryProgress{a, s} }, func(r voice.Result) { finished <- r }, 10*time.Millisecond); err != nil {
				t.Fatal(err)
			}
			receiveRetry(t, svc.attempts).done(voice.Result{Status: status})
			if got := receiveRetry(t, finished); got.Status != status {
				t.Fatalf("final status = %q", got.Status)
			}
			select {
			case <-svc.attempts:
				t.Fatal("unexpected retry")
			case p := <-progress:
				t.Fatalf("unexpected progress: %+v", p)
			case <-time.After(30 * time.Millisecond):
			}
		})
	}
}
func TestFilteredRetryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := &retryStarter{make(chan retryAttempt, 2)}
	progress := make(chan retryProgress, 1)
	finished := make(chan voice.Result, 1)
	if err := startFilteredWithRetry(ctx, svc, voice.FilteredRequest{}, func(a int, s string) { progress <- retryProgress{a, s} }, func(r voice.Result) { finished <- r }, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	receiveRetry(t, svc.attempts).done(voice.Result{Status: "no_answer"})
	receiveRetry(t, progress)
	cancel()
	if got := receiveRetry(t, finished); got.Status != "failed" {
		t.Fatalf("final status = %q", got.Status)
	}
	select {
	case <-svc.attempts:
		t.Fatal("retry started after cancellation")
	case <-time.After(150 * time.Millisecond):
	}
}
