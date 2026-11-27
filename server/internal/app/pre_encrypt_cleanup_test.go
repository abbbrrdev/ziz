package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupPreEncryptBackupsRemovesOnlyOldEnoughDirs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	mk := func(name string) {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mk(".encrypted-backup-2026-11-20") // 8 days old — past a 7-day retention
	mk(".encrypted-backup-2026-11-25") // 3 days old — kept
	mk(".pre-encrypt-2020-01-01")      // legacy backups are not subject to this cleanup
	mk("pre-encrypt-2020-01-01/legacy/.encrypted-backup-2020-01-01")
	mk("docs")
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	removed, err := cleanupPreEncryptBackups(dir, 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, ".encrypted-backup-2026-11-20")); !os.IsNotExist(err) {
		t.Fatal("old backup dir should be gone")
	}
	if _, err := os.Stat(filepath.Join(dir, ".encrypted-backup-2026-11-25")); err != nil {
		t.Fatal("recent backup dir must survive")
	}
	if _, err := os.Stat(filepath.Join(dir, "docs")); err != nil {
		t.Fatal("unrelated directory must survive")
	}
	for _, path := range []string{".pre-encrypt-2020-01-01", "pre-encrypt-2020-01-01/legacy/.encrypted-backup-2020-01-01"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Fatalf("legacy or snapshot must survive: %s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal("unrelated file must survive")
	}
}

func TestCleanupPreEncryptBackupsDisabledAtZero(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".encrypted-backup-2020-01-01"), 0o700); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupPreEncryptBackups(dir, 0, time.Now())
	if err != nil || removed != 0 {
		t.Fatalf("removed=%d err=%v, want 0/nil", removed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".encrypted-backup-2020-01-01")); err != nil {
		t.Fatal("retentionDays=0 must disable cleanup entirely")
	}
}

func TestCleanupPreEncryptBackupsMissingDataDirIsNoop(t *testing.T) {
	removed, err := cleanupPreEncryptBackups(filepath.Join(t.TempDir(), "missing"), 7, time.Now())
	if err != nil || removed != 0 {
		t.Fatalf("removed=%d err=%v, want 0/nil", removed, err)
	}
}
