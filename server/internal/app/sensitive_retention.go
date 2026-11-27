package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/config"
)

// startSensitiveRetention runs once immediately and then hourly. Export links
// expire exactly at their deadline; disk cleanup can lag by at most an hour.
func (a *app) startSensitiveRetention(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.cleanSensitiveFiles()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.cleanSensitiveFiles()
			}
		}
	}()
}

func (a *app) cleanSensitiveFiles() {
	ttl, err := config.CallRecordingRetention()
	if err == nil {
		err = cleanCallRecording(a.cfg.DataDir, ttl, time.Now())
	}
	if err != nil {
		a.log.Warn("call recording cleanup", "err", err)
	}
	if a.exports != nil {
		if err := a.exports.Prune(); err != nil {
			a.log.Warn("export cleanup", "err", err)
		}
	}
}

func cleanCallRecording(dir string, ttl time.Duration, now time.Time) error {
	path := filepath.Join(dir, "last-call.wav")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.ModTime().After(now.Add(-ttl)) {
		return nil
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
