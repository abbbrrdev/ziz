package photoedit

import "testing"

func TestStoreAllowAndMarkDailyLimit(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	const owner, date, limit = "tg:1", "2026-11-19", 2
	for range limit {
		if !s.Allow(owner, date, limit) {
			t.Fatal("should still be allowed")
		}
		if err := s.Mark(owner, date); err != nil {
			t.Fatal(err)
		}
	}
	if s.Allow(owner, date, limit) {
		t.Fatal("limit reached, should not be allowed")
	}
	if s.Allow(owner, "2026-11-20", limit) == false {
		t.Fatal("a new day should reset the limit")
	}
}

func TestStorePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s1, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Mark("tg:1", "2026-11-19"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if s2.Allow("tg:1", "2026-11-19", 1) {
		t.Fatal("limit should have persisted across reopen")
	}
}
