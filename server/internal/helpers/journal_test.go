package helpers

import (
	"testing"
	"time"
)

func TestAddEntryRequiresKnownHelper(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	if _, err := s.AddEntry("tg:1", "nope", "text", false, time.Now()); err == nil {
		t.Fatal("expected an error for an unknown helper")
	}
}

func TestAddEntryClampsLength(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	long := make([]byte, maxEntryLen+200)
	for i := range long {
		long[i] = 'a'
	}
	e, err := s.AddEntry("tg:1", h.ID, string(long), false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Text) != maxEntryLen {
		t.Fatalf("len = %d, want %d", len(e.Text), maxEntryLen)
	}
}

func TestDueRespectsScheduleAndPause(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h := testHelper("tg:1", Meal)
	h.CheckinTimes = []string{"19:00"}
	h, err := s.Create(h, 5)
	if err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	at := time.Date(2026, 1, 5, 19, 0, 0, 0, loc) // a Monday
	due := s.Due(at)
	if len(due) != 1 || due[0].ID != h.ID {
		t.Fatalf("due = %+v", due)
	}
	if due := s.Due(at.Add(time.Minute)); len(due) != 0 {
		t.Fatalf("a minute later it should not be due: %+v", due)
	}
	if err := s.SetPaused("tg:1", h.ID, true); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(at); len(due) != 0 {
		t.Fatalf("a paused helper must never be due: %+v", due)
	}
}

func TestDueRespectsWeekdays(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h := testHelper("tg:1", Gym)
	h.CheckinTimes = []string{"19:00"}
	h.Weekdays = []int{1, 3, 5} // Mon/Wed/Fri
	h, err := s.Create(h, 5)
	if err != nil {
		t.Fatal(err)
	}
	monday := time.Date(2026, 1, 5, 19, 0, 0, 0, time.UTC)
	tuesday := monday.AddDate(0, 0, 1)
	if due := s.Due(monday); len(due) != 1 {
		t.Fatalf("Monday should be due: %+v", due)
	}
	if due := s.Due(tuesday); len(due) != 0 {
		t.Fatalf("Tuesday should not be due: %+v", due)
	}
}

func TestStreakGymRequiresDoneEntries(t *testing.T) {
	h := testHelper("tg:1", Gym)
	h.Weekdays = nil // every day, to keep the test simple
	today := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	h.Entries = []Entry{
		{At: today.AddDate(0, 0, -2), Text: "сходил", Done: true},
		{At: today.AddDate(0, 0, -1), Text: "сходил", Done: true},
	}
	if got := Streak(h, today); got != 2 {
		t.Fatalf("streak = %d, want 2", got)
	}
	h.Entries = append(h.Entries, Entry{At: today.AddDate(0, 0, -3), Text: "пропустил", Done: false})
	if got := Streak(h, today); got != 2 {
		t.Fatalf("an explicit miss further back must not extend the streak: %d", got)
	}
}

func TestStreakGymBreaksOnMissedDay(t *testing.T) {
	h := testHelper("tg:1", Gym)
	h.Weekdays = nil
	today := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	h.Entries = []Entry{
		{At: today, Text: "сходил", Done: true},
		{At: today.AddDate(0, 0, -1), Text: "пропустил", Done: false},
		{At: today.AddDate(0, 0, -2), Text: "сходил", Done: true},
	}
	if got := Streak(h, today); got != 1 {
		t.Fatalf("streak = %d, want 1 (yesterday's miss breaks it)", got)
	}
}

func TestStreakMealCountsAnyEntry(t *testing.T) {
	h := testHelper("tg:1", Meal)
	today := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	h.Entries = []Entry{
		{At: today, Text: "съел суп"},
		{At: today.AddDate(0, 0, -1), Text: "съел борщ"},
	}
	if got := Streak(h, today); got != 2 {
		t.Fatalf("streak = %d, want 2 (any entry counts for a meal tracker)", got)
	}
}

func TestStreakTodayMissingDoesNotBreak(t *testing.T) {
	h := testHelper("tg:1", Meal)
	today := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	h.Entries = []Entry{{At: today.AddDate(0, 0, -1), Text: "съел борщ"}}
	if got := Streak(h, today); got != 1 {
		t.Fatalf("streak = %d, want 1 (today just hasn't happened yet)", got)
	}
}

func TestAllowDailyMessageRespectsLimit(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	if !s.AllowDailyMessage("tg:1", "2026-01-10", 2) {
		t.Fatal("first message of the day should be allowed")
	}
	if err := s.MarkMessageSent("tg:1", "2026-01-10"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkMessageSent("tg:1", "2026-01-10"); err != nil {
		t.Fatal(err)
	}
	if s.AllowDailyMessage("tg:1", "2026-01-10", 2) {
		t.Fatal("a third message the same day must be refused")
	}
	if !s.AllowDailyMessage("tg:1", "2026-01-11", 2) {
		t.Fatal("the next day resets the counter")
	}
}
