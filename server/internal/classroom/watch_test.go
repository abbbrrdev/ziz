package classroom

import "testing"

func TestWatchDedup(t *testing.T) {
	w, err := OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if w.Reminded("tg:1", "w1", "2026-11-20") {
		t.Fatal("should not be reminded yet")
	}
	if err := w.MarkReminded("tg:1", "w1", "2026-11-20"); err != nil {
		t.Fatal(err)
	}
	if !w.Reminded("tg:1", "w1", "2026-11-20") {
		t.Fatal("should now be marked reminded")
	}
	// A moved deadline is eligible again.
	if w.Reminded("tg:1", "w1", "2026-11-25") {
		t.Fatal("a new due date should not be considered already reminded")
	}
}

func TestWatchPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	w, err := OpenWatch(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.MarkReminded("tg:1", "w1", "2026-11-20"); err != nil {
		t.Fatal(err)
	}
	w2, err := OpenWatch(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if !w2.Reminded("tg:1", "w1", "2026-11-20") {
		t.Fatal("reminder state should survive reopening the store")
	}
}

func TestWatchForget(t *testing.T) {
	w, err := OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	_ = w.MarkReminded("tg:1", "w1", "2026-11-20")
	if err := w.Forget("tg:1"); err != nil {
		t.Fatal(err)
	}
	if w.Reminded("tg:1", "w1", "2026-11-20") {
		t.Fatal("forgotten handle should not be reminded")
	}
}
