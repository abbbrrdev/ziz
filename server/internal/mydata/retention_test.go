package mydata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetentionPrune(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32), 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.now = func() time.Time { return now }
	token, err := s.Put("owner", "data.zip", []byte("data"))
	if err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(s.dir, strings.Repeat("a", 48)+".zip")
	if err := os.WriteFile(orphan, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-3 * time.Hour)
	if err := os.Chtimes(orphan, old, old); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(token); err != nil {
		t.Fatal("expired too early", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("orphan remains", err)
	}
	now = now.Add(time.Hour)
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.filename(token)); !os.IsNotExist(err) {
		t.Fatal("expired archive remains", err)
	}
	if _, _, err := s.Get(token); err == nil {
		t.Fatal("expired link works")
	}
}
