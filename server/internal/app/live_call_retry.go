package app

import (
	"context"
	"time"

	"github.com/rauan/ziz/internal/voice"
)

// startFilteredWithRetry reuses the original confirmed request, never a new card.
// Only an unanswered or busy SIP attempt is eligible for one retry.
func startFilteredWithRetry(ctx context.Context, svc filteredCallStarter, req voice.FilteredRequest, progress func(int, string), finish func(voice.Result), delay time.Duration) error {
	var start func(int) error
	start = func(attempt int) error {
		current := req
		current.Progress = func(status string) { progress(attempt, status) }
		_, err := svc.StartFiltered(ctx, current, func(result voice.Result) {
			if attempt != 1 || result.Status != "no_answer" {
				finish(result)
				return
			}
			progress(attempt, "retry")
			go func() {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					finish(voice.Result{Status: "failed"})
				case <-timer.C:
					if err := start(2); err != nil {
						finish(voice.Result{Status: "failed"})
					}
				}
			}()
		})
		return err
	}
	return start(1)
}
