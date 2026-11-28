package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/calllog"
)

// initLiveCallLog is called during startup only when live calls are explicitly enabled.
// It must run once before handlers or cleanup workers access callLog.
func (a *app) initLiveCallLog() error {
	if a.callLog != nil {
		return fmt.Errorf("live call log already initialized")
	}
	store, err := calllog.Open(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("open live call log: %w", err)
	}
	a.callLog = store
	return nil
}

// runLiveCallLogCleanup periodically removes expired entries until ctx ends.
// Open already performs the initial cleanup; callers own this worker's lifecycle.
func (a *app) runLiveCallLogCleanup(ctx context.Context) {
	if a.callLog == nil {
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.callLog.Cleanup(); err != nil {
				a.log.Error("live call log cleanup failed", "error", err)
			}
		}
	}
}
