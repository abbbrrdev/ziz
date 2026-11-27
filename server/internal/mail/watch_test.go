package mail

import (
	"testing"
	"time"
)

func TestCandidateFiltersBulkMail(t *testing.T) {
	bulk := Message{Labels: []string{"CATEGORY_PROMOTIONS"}, Subject: "Скидка -50%"}
	if Candidate(bulk) {
		t.Fatal("promo mail must never become a candidate")
	}
}

func TestCandidatePrimaryInbox(t *testing.T) {
	m := Message{Labels: []string{"INBOX"}, Subject: "Привет"}
	if !Candidate(m) {
		t.Fatal("primary-tab mail (no CATEGORY_* label) should be a candidate")
	}
}

func TestCandidateKeywordOutsidePrimary(t *testing.T) {
	m := Message{Labels: []string{"CATEGORY_UPDATES"}, Subject: "Счёт на оплату №42"}
	if !Candidate(m) {
		t.Fatal("billing keyword should qualify even outside Primary")
	}
	m2 := Message{Labels: []string{"CATEGORY_UPDATES"}, Subject: "Ваш заказ отправлен"}
	if Candidate(m2) {
		t.Fatal("no keyword and not Primary: should not be a candidate")
	}
}

func TestWatchSeedAndAdvance(t *testing.T) {
	dir := t.TempDir()
	w, err := OpenWatch(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if w.HistoryID("tg:1") != "" {
		t.Fatal("unseeded handle should have empty history id")
	}
	if err := w.Seed("tg:1", "100"); err != nil {
		t.Fatal(err)
	}
	if w.HistoryID("tg:1") != "100" {
		t.Fatalf("got %q", w.HistoryID("tg:1"))
	}
	if err := w.Advance("tg:1", "150"); err != nil {
		t.Fatal(err)
	}
	if w.HistoryID("tg:1") != "150" {
		t.Fatalf("got %q", w.HistoryID("tg:1"))
	}

	w2, err := OpenWatch(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if w2.HistoryID("tg:1") != "150" {
		t.Fatal("state should survive reopening data/mail.json")
	}
}

func TestWatchDailyLimit(t *testing.T) {
	w, err := OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	today := "2026-11-09"
	for i := 0; i < 3; i++ {
		if !w.Allow("tg:1", today, 3) {
			t.Fatalf("notification %d should be allowed", i)
		}
		if err := w.MarkNotified("tg:1", today); err != nil {
			t.Fatal(err)
		}
	}
	if w.Allow("tg:1", today, 3) {
		t.Fatal("4th notification should be blocked by the daily limit")
	}
	tomorrow := "2026-11-10"
	if !w.Allow("tg:1", tomorrow, 3) {
		t.Fatal("limit should reset on a new day")
	}
}

func TestWatchForget(t *testing.T) {
	w, err := OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Seed("tg:1", "100")
	if err := w.Forget("tg:1"); err != nil {
		t.Fatal(err)
	}
	if w.HistoryID("tg:1") != "" {
		t.Fatal("forgotten handle should be gone")
	}
}

func TestQuietHours(t *testing.T) {
	loc := time.UTC
	cases := []struct {
		hour  int
		quiet bool
	}{{23, true}, {0, true}, {8, true}, {9, false}, {12, false}, {21, false}, {22, true}}
	for _, c := range cases {
		now := time.Date(2026, 11, 9, c.hour, 0, 0, 0, loc)
		if got := QuietHours(now); got != c.quiet {
			t.Errorf("hour %d: got quiet=%v, want %v", c.hour, got, c.quiet)
		}
	}
}
