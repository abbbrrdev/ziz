package watch

import (
	"testing"
	"time"
)

func newTestStore(t *testing.T, now time.Time) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	return s
}

func TestCreateClampsIntervalAndSchedulesFirstCheckNow(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w, err := s.Create(Watch{Owner: "tg:1", Query: "аренда", URL: "https://example.test/feed.xml", Interval: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if w.Interval != MinInterval {
		t.Fatalf("interval = %v, want clamped to %v", w.Interval, MinInterval)
	}
	if !w.NextCheck.Equal(now) {
		t.Fatalf("NextCheck = %v, want first check right away (%v)", w.NextCheck, now)
	}
	if w.ID == "" || !w.Enabled {
		t.Fatalf("created watch not ready: %+v", w)
	}
}

func TestCreateRejectsInvalidWatch(t *testing.T) {
	s := newTestStore(t, time.Now())
	if _, err := s.Create(Watch{Owner: "tg:1", URL: "https://example.test"}); err != ErrEmptyQuery {
		t.Fatalf("err = %v, want ErrEmptyQuery", err)
	}
}

func TestCountActiveIgnoresOthersAndCancelled(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w1, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	_, _ = s.Create(Watch{Owner: "tg:1", Query: "b", URL: "https://example.test/b"})
	_, _ = s.Create(Watch{Owner: "tg:2", Query: "c", URL: "https://example.test/c"})
	if n := s.CountActive("tg:1"); n != 2 {
		t.Fatalf("CountActive(tg:1) = %d, want 2", n)
	}
	if err := s.Cancel("tg:1", w1.ID); err != nil {
		t.Fatal(err)
	}
	if n := s.CountActive("tg:1"); n != 1 {
		t.Fatalf("after cancel, CountActive(tg:1) = %d, want 1", n)
	}
}

func TestCancelRejectsWrongOwner(t *testing.T) {
	s := newTestStore(t, time.Now())
	w, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	if err := s.Cancel("tg:2", w.ID); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound for someone else's watch", err)
	}
}

func TestFindActiveByQueryMatchesFragmentCaseInsensitively(t *testing.T) {
	s := newTestStore(t, time.Now())
	_, _ = s.Create(Watch{Owner: "tg:1", Query: "Аренда 2 комнаты в Есиле", URL: "https://example.test/a"})
	_, _ = s.Create(Watch{Owner: "tg:1", Query: "iPhone 17 Pro дешевле 500 тысяч", URL: "https://example.test/b"})
	got := s.FindActiveByQuery("tg:1", "есиле")
	if len(got) != 1 || got[0].Query != "Аренда 2 комнаты в Есиле" {
		t.Fatalf("got %+v", got)
	}
	if len(s.FindActiveByQuery("tg:1", "iphone")) != 1 {
		t.Fatal("should match the iPhone watch case-insensitively")
	}
	if len(s.FindActiveByQuery("tg:1", "машина")) != 0 {
		t.Fatal("unrelated fragment must match nothing")
	}
}

func TestDueAndTouchScheduleNextCheckWithJitter(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	if due := s.Due(now); len(due) != 1 {
		t.Fatalf("freshly created watch must be due immediately: %+v", due)
	}
	if err := s.Touch(w.ID, now); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(now); len(due) != 0 {
		t.Fatalf("just-touched watch must not be due again immediately: %+v", due)
	}
	got, _ := s.Get(w.ID)
	gap := got.NextCheck.Sub(now)
	lo, hi := time.Duration(float64(MinInterval)*0.79), time.Duration(float64(MinInterval)*1.21)
	if gap < lo || gap > hi {
		t.Fatalf("next check gap = %v, want within ~20%% jitter of %v", gap, MinInterval)
	}
	if due := s.Due(now.Add(2 * MinInterval)); len(due) != 1 {
		t.Fatal("well past the jittered interval, the watch must be due again")
	}
}

func TestSeenAndRecordMatchDedup(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	it := Item{ID: "1", Price: 100}
	if s.Seen(w.ID, it.Hash()) {
		t.Fatal("nothing recorded yet")
	}
	if err := s.RecordMatch(w.ID, it.Hash(), now); err != nil {
		t.Fatal(err)
	}
	if !s.Seen(w.ID, it.Hash()) {
		t.Fatal("must be seen after RecordMatch")
	}
	got, _ := s.Get(w.ID)
	if got.Hits != 1 {
		t.Fatalf("Hits = %d, want 1", got.Hits)
	}
}

func TestNotifyBudgetLeftResetsOnNewDay(t *testing.T) {
	day1 := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, day1)
	w, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	for i := 0; i < 3; i++ {
		if !s.NotifyBudgetLeft(w.ID, day1, 3) {
			t.Fatalf("iteration %d: budget should not be exhausted yet", i)
		}
		if err := s.RecordMatch(w.ID, Item{ID: "x", Price: float64(i)}.Hash(), day1); err != nil {
			t.Fatal(err)
		}
	}
	if s.NotifyBudgetLeft(w.ID, day1, 3) {
		t.Fatal("budget of 3 must be exhausted after 3 notifications")
	}
	day2 := day1.Add(24 * time.Hour)
	if !s.NotifyBudgetLeft(w.ID, day2, 3) {
		t.Fatal("budget must reset on a new day")
	}
}

func TestSweepDisablesExpiredWatchesOnce(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w, _ := s.Create(Watch{Owner: "tg:1", Query: "a", URL: "https://example.test/a"})
	s.mu.Lock()
	s.disk.Watches[w.ID].ExpiresAt = now.Add(-time.Minute)
	s.mu.Unlock()

	expired := s.Sweep(now)
	if len(expired) != 1 || expired[0].ID != w.ID {
		t.Fatalf("expired = %+v", expired)
	}
	got, _ := s.Get(w.ID)
	if got.Enabled {
		t.Fatal("expired watch must be disabled")
	}
	if len(s.Sweep(now)) != 0 {
		t.Fatal("sweeping again must not re-report the same watch")
	}
}

func TestThresholdStatePersistsBaselineResetAndCrossing(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	s := newTestStore(t, now)
	w, err := s.Create(Watch{
		Owner: "tg:1", Query: "курс доллара выше 520", Source: SourceNBKRates, URL: NBKRatesURL,
		Currency: "USD", Threshold: 520, ThresholdDirection: "above",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordThresholdState(w.ID, false); err != nil {
		t.Fatal(err)
	}
	known, met, lastNotified, err := s.ThresholdState(w.ID)
	if err != nil || !known || met || lastNotified != 0 {
		t.Fatalf("baseline = known:%v met:%v lastNotified:%v err:%v", known, met, lastNotified, err)
	}
	if err := s.RecordThresholdCrossing(w.ID, true, 525.5, now); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(w.ID)
	if !got.ThresholdKnown || !got.ThresholdMet || got.Hits != 1 || got.NotifiedToday != 1 || got.LastNotifiedValue != 525.5 {
		t.Fatalf("crossing not persisted: %+v", got)
	}
	if err := s.RecordThresholdState(w.ID, false); err != nil {
		t.Fatal(err)
	}
	_, met, _, err = s.ThresholdState(w.ID)
	if err != nil || met {
		t.Fatalf("reverse crossing must reset state: met:%v err:%v", met, err)
	}
}
