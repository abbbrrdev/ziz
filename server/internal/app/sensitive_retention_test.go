package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanCallRecording(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "last-call.wav")
	now := time.Now()
	if err := os.WriteFile(path, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, now.Add(-6*24*time.Hour), now.Add(-6*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := cleanCallRecording(dir, 7*24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("removed fresh recording", err)
	}
	if err := os.Chtimes(path, now.Add(-7*24*time.Hour), now.Add(-7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := cleanCallRecording(dir, 7*24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expired recording remains", err)
	}
	if err := cleanCallRecording(dir, time.Hour, now); err != nil {
		t.Fatal(err)
	}
}
