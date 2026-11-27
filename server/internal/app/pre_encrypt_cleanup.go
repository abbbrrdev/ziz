package app

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// startPreEncryptCleanup periodically removes data/.encrypted-backup-<date>/
// backup directories (задача 54 — the copy every store's migration makes of
// a legacy plaintext file before encrypting it) once they're older than
// cfg.PreEncryptRetentionDays. 0 disables cleanup entirely — every backup
// is kept until someone removes it by hand.
func (a *app) startPreEncryptCleanup(ctx context.Context, wg *sync.WaitGroup) {
	if a.cfg.PreEncryptRetentionDays <= 0 {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.cleanupPreEncryptBackupsOnce()
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.cleanupPreEncryptBackupsOnce()
			}
		}
	}()
}

func (a *app) cleanupPreEncryptBackupsOnce() {
	removed, err := cleanupPreEncryptBackups(a.cfg.DataDir, a.cfg.PreEncryptRetentionDays, time.Now())
	if err != nil {
		a.log.Warn("pre-encrypt cleanup", "err", err)
	}
	if removed > 0 {
		a.log.Info("pre-encrypt cleanup", "removed", removed)
	}
}

var preEncryptDirName = regexp.MustCompile(`^\.encrypted-backup-(\d{4}-\d{2}-\d{2})$`)

// cleanupPreEncryptBackups removes every .encrypted-backup-<date> directory
// directly under dataDir whose date is more than retentionDays old. The
// date comes from the directory's own name (set once at migration time),
// not mtime, so retention is exact regardless of filesystem timestamp
// quirks (bind mounts, backup restores, etc). Only names and a count are
// ever logged — never which files were inside.
func cleanupPreEncryptBackups(dataDir string, retentionDays int, now time.Time) (removed int, err error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	entries, readErr := os.ReadDir(dataDir)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, nil
		}
		return 0, readErr
	}
	cutoff := now.AddDate(0, 0, -retentionDays)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m := preEncryptDirName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		dirDate, parseErr := time.ParseInLocation(time.DateOnly, m[1], time.UTC)
		if parseErr != nil {
			continue
		}
		if dirDate.After(cutoff) {
			continue
		}
		if rmErr := os.RemoveAll(filepath.Join(dataDir, e.Name())); rmErr != nil {
			err = rmErr
			continue
		}
		removed++
	}
	return removed, err
}
