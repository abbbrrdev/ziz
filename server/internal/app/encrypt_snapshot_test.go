package app

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnapshotData(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "file"), []byte("before"), 0644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	if err := snapshotData(dir, now); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(dir, "pre-encrypt-2026-11-28")
	got, err := os.ReadFile(filepath.Join(snap, "nested", "file"))
	if err != nil || string(got) != "before" {
		t.Fatalf("snapshot: %q %v", got, err)
	}
	for _, tc := range []struct {
		path string
		mode os.FileMode
	}{{snap, 0700}, {filepath.Join(snap, "nested"), 0700}, {filepath.Join(snap, "nested", "file"), 0600}} {
		info, err := os.Stat(tc.path)
		if err != nil || info.Mode().Perm() != tc.mode {
			t.Fatalf("mode %s: %v %v", tc.path, info, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "file"), []byte("after"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := snapshotData(dir, now.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(snap, "nested", "file"))
	if string(got) != "before" {
		t.Fatal("snapshot overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "pre-encrypt-2026-11-29")); !os.IsNotExist(err) {
		t.Fatal("unexpected second snapshot")
	}
}

func TestSnapshotUnreadableDirectoryDoesNotPublish(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read chmod 000 directory")
	}
	dir := t.TempDir()
	blocked := filepath.Join(dir, "blocked")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "file"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0700) })
	err := snapshotData(dir, time.Date(2026, 11, 27, 22, 30, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), blocked) {
		t.Fatalf("expected path-specific snapshot error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pre-encrypt-2026-11-28")); !os.IsNotExist(err) {
		t.Fatalf("partial snapshot published: %v", err)
	}
}

func TestSnapshotCopiesSymlinkSkipsSocketAndSingleton(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "zs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	profile := filepath.Join(dir, "browser", strings.Repeat("a", 64))
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "target"), []byte("target"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../target", filepath.Join(profile, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("SingletonSocket", filepath.Join(profile, "SingletonCookie")); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Skipf("unix socket unavailable: %v", err)
	}
	defer ln.Close()
	now := time.Date(2026, 11, 27, 22, 30, 0, 0, time.UTC)
	if err := snapshotData(dir, now); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(dir, "pre-encrypt-2026-11-27")
	link := filepath.Join(snap, "browser", strings.Repeat("a", 64), "link")
	got, err := os.Readlink(link)
	if err != nil || got != "../target" {
		t.Fatalf("symlink copy=%q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(snap, "s")); !os.IsNotExist(err) {
		t.Fatalf("socket copied: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(snap, "browser", strings.Repeat("a", 64), "SingletonCookie")); !os.IsNotExist(err) {
		t.Fatalf("Singleton copied: %v", err)
	}
}

func TestSnapshotNameTimezoneAndFallback(t *testing.T) {
	now := time.Date(2026, 11, 27, 22, 30, 0, 0, time.UTC)
	if got := snapshotName(now, "Asia/Almaty"); got != "pre-encrypt-2026-11-28" {
		t.Fatalf("Almaty snapshot name=%s", got)
	}
	if got := snapshotName(now, ""); got != "pre-encrypt-2026-11-27" {
		t.Fatalf("empty timezone fallback=%s", got)
	}
	if got := snapshotName(now, "invalid/zone"); got != "pre-encrypt-2026-11-27" {
		t.Fatalf("invalid timezone fallback=%s", got)
	}
}

func TestSnapshotRecognizesExistingUTCSnapshotName(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "pre-encrypt-2026-11-27")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new-file"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 22, 30, 0, 0, time.UTC)
	if err := snapshotDataNamed(dir, now, snapshotName(now, "Asia/Almaty"), true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pre-encrypt-2026-11-28")); !os.IsNotExist(err) {
		t.Fatalf("duplicated snapshot: %v", err)
	}
}

func TestLegacyMoveRetryAndCollision(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	nested := filepath.Join(dir, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(nested, ".pre-encrypt-secret")
	if err := os.WriteFile(src, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := snapshotData(dir, now); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "pre-encrypt-2026-11-28", "legacy", "nested", ".pre-encrypt-secret")
	if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
		t.Fatalf("legacy: %q %v", b, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source remains: %v", err)
	}
	if err := os.Link(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := snapshotData(dir, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("retry left source: %v", err)
	}
	if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := snapshotData(dir, now); err == nil {
		t.Fatal("expected collision")
	}
	if b, _ := os.ReadFile(src); string(b) != "new" {
		t.Fatal("source changed")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old" {
		t.Fatal("destination changed")
	}
}

func TestLegacyRequiresSnapshotWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "state.corrupt-123")
	if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := snapshotDataWithMode(dir, time.Now(), false); err == nil {
		t.Fatal("expected error")
	}
	if b, err := os.ReadFile(src); err != nil || string(b) != "data" {
		t.Fatalf("source: %q %v", b, err)
	}
}

func TestLegacyDirectory(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a", ".pre-encrypt-backup", "nested")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(src, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "state"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := snapshotData(dir, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "pre-encrypt-2026-11-28", "legacy", "a", ".pre-encrypt-backup", "nested", "state")
	if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
		t.Fatalf("legacy: %q %v", b, err)
	}
	if info, err := os.Stat(filepath.Join(filepath.Dir(dst), "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", ".pre-encrypt-backup")); !os.IsNotExist(err) {
		t.Fatalf("source remains: %v", err)
	}
}
