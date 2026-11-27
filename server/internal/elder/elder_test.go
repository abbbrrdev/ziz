package elder

import (
	"testing"
	"time"
)

func testElder(phone string) Elder {
	return Elder{
		Phone:   phone,
		Name:    "Роза апа",
		Helpers: []Helper{{Handle: "tg:1", Name: "Рауан"}},
	}
}

func TestAddStartsWithAllThreeConsentsFalse(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	e, err := s.Add(testElder("+7 701 111-11-11"))
	if err != nil {
		t.Fatal(err)
	}
	if e.ConsentHelp || e.ConsentAlerts || e.ConsentDigest {
		t.Fatalf("a freshly added elder must not be consented to anything: %+v", e)
	}
	if e.Phone != "+77011111111" {
		t.Fatalf("phone not normalized: %q", e.Phone)
	}
}

func TestAddRejectsMissingHelper(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	e := testElder("+77011111111")
	e.Helpers = nil
	if _, err := s.Add(e); err == nil {
		t.Fatal("expected error without at least one helper")
	}
}

func TestAddRejectsDuplicatePhone(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(testElder("87011111111")); err == nil {
		t.Fatal("expected duplicate-phone error")
	}
}

func TestSetConsentAreaIndependentPerArea(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.SetConsentArea("87011111111", AreaHelp, true, now); err != nil {
		t.Fatal(err)
	}
	e, _ := s.FindByPhone("+77011111111")
	if !e.ConsentHelp {
		t.Fatal("ConsentHelp did not stick")
	}
	if e.ConsentAlerts || e.ConsentDigest {
		t.Fatalf("saying yes to help must not imply the other two areas: %+v", e)
	}
	if !e.ConsentAt.Equal(now) {
		t.Fatalf("consent_at = %v, want %v", e.ConsentAt, now)
	}
	if err := s.SetConsentArea("+77011111111", AreaAlerts, true, now); err != nil {
		t.Fatal(err)
	}
	e, _ = s.FindByPhone("+77011111111")
	if !e.ConsentAlerts || e.ConsentDigest {
		t.Fatalf("alerts should now be on, digest still off: %+v", e)
	}
	// Revoking one area must not touch the others.
	if err := s.SetConsentArea("+77011111111", AreaHelp, false, now); err != nil {
		t.Fatal(err)
	}
	e, _ = s.FindByPhone("+77011111111")
	if e.ConsentHelp || !e.ConsentAlerts {
		t.Fatalf("revoking help must not revoke alerts: %+v", e)
	}
}

func TestSetConsentAreaRejectsUnknownArea(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", "money", true, time.Now()); err == nil {
		t.Fatal("expected an error for an unknown consent area")
	}
}

func TestListOnlyReturnsOwnHelper(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	rosa := testElder("+77011111111")
	rosa.Helpers = []Helper{{Handle: "tg:1", Name: "Рауан"}}
	if _, err := s.Add(rosa); err != nil {
		t.Fatal(err)
	}
	dana := testElder("+77022222222")
	dana.Name = "Дана апа"
	dana.Helpers = []Helper{{Handle: "tg:2", Name: "Аня"}}
	if _, err := s.Add(dana); err != nil {
		t.Fatal(err)
	}
	got := s.List("tg:1")
	if len(got) != 1 || got[0].Name != "Роза апа" {
		t.Fatalf("expected only Роза апа for tg:1, got %+v", got)
	}
	if len(s.List("tg:999")) != 0 {
		t.Fatal("unrelated helper must see nothing")
	}
}

func TestInQuietHours(t *testing.T) {
	cases := []struct {
		hhmm string
		want bool
	}{
		{"21:59", false},
		{"22:00", true},
		{"23:30", true},
		{"00:00", true},
		{"07:59", true},
		{"08:00", false},
		{"12:00", false},
		{"not-a-time", false},
	}
	for _, c := range cases {
		if got := InQuietHours(c.hhmm); got != c.want {
			t.Errorf("InQuietHours(%q) = %v, want %v", c.hhmm, got, c.want)
		}
	}
}

func TestAddReminderRejectsQuietHours(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddReminder("+77011111111", "23:00", "таблетки"); err == nil {
		t.Fatal("expected a quiet-hours rejection")
	}
	if _, err := s.AddReminder("+77011111111", "06:00", "таблетки"); err == nil {
		t.Fatal("expected a quiet-hours rejection")
	}
	if _, err := s.AddReminder("+77011111111", "20:00", "таблетки"); err != nil {
		t.Fatalf("20:00 is outside quiet hours and should be accepted: %v", err)
	}
}

func TestReminderScheduleAndDue(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "вечерние таблетки")
	if err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	before := time.Date(2026, 1, 1, 19, 59, 0, 0, loc)
	if due := s.Due(before); len(due) != 0 {
		t.Fatalf("not due yet: %+v", due)
	}
	at := time.Date(2026, 1, 1, 20, 0, 0, 0, loc)
	due := s.Due(at)
	if len(due) != 1 || due[0].Reminder.ID != rem.ID {
		t.Fatalf("expected one due reminder, got %+v", due)
	}
	if err := s.MarkReminderCalled("+77011111111", rem.ID, at); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(at); len(due) != 0 {
		t.Fatalf("must not fire twice the same day: %+v", due)
	}
	// A different day fires again.
	tomorrow := at.AddDate(0, 0, 1)
	if due := s.Due(tomorrow); len(due) != 1 {
		t.Fatalf("expected it due again tomorrow, got %+v", due)
	}
}

func TestReminderWithoutHelpConsentNeverDue(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddReminder("+77011111111", "20:00", "таблетки"); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	if due := s.Due(at); len(due) != 0 {
		t.Fatalf("a profile without AreaHelp consent must never ring: %+v", due)
	}
}

func TestDueNeverFiresDuringQuietHours(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Force a reminder "inside" quiet hours straight into storage, bypassing
	// AddReminder's own check — defense in depth must still hold in Due.
	s.disk.Elders[0].Schedule = append(s.disk.Elders[0].Schedule, Reminder{ID: "r9", Time: "23:00", Text: "обход"})
	at := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	if due := s.Due(at); len(due) != 0 {
		t.Fatalf("Due must never fire during quiet hours, even for a reminder scheduled then: %+v", due)
	}
}

func TestMissedCallEscalatesAndAutoPauses(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	n, paused, err := s.MissedCall("+77011111111", rem.ID, day1)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || paused {
		t.Fatalf("first miss: n=%d paused=%v, want 1/false", n, paused)
	}
	day2 := day1.AddDate(0, 0, 1)
	n, paused, err = s.MissedCall("+77011111111", rem.ID, day2)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || paused {
		t.Fatalf("second miss (escalate to helpers): n=%d paused=%v, want 2/false", n, paused)
	}
	day3 := day2.AddDate(0, 0, 1)
	n, paused, err = s.MissedCall("+77011111111", rem.ID, day3)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || !paused {
		t.Fatalf("third consecutive miss must auto-pause: n=%d paused=%v, want 3/true", n, paused)
	}
	e, _ := s.FindByPhone("+77011111111")
	if !e.Schedule[0].Paused {
		t.Fatal("the reminder itself should now be marked Paused")
	}
	// Paused reminders never come up as due again.
	if err := s.SetConsentArea("+77011111111", AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	if due := s.Due(at); len(due) != 0 {
		t.Fatalf("a paused reminder must not be due: %+v", due)
	}
}

func TestResumeReminderClearsPauseAndMissedStreak(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if _, _, err := s.MissedCall("+77011111111", rem.ID, day.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ResumeReminder("+77011111111", rem.ID); err != nil {
		t.Fatal(err)
	}
	e, _ := s.FindByPhone("+77011111111")
	if e.Schedule[0].Paused {
		t.Fatal("resume should clear Paused")
	}
	at := day.AddDate(0, 0, 5)
	if due := s.Due(at); len(due) != 1 {
		t.Fatalf("a resumed reminder should be due again, got %+v", due)
	}
	// The streak was reset, so one more miss is "first", not an immediate re-pause.
	n, paused, err := s.MissedCall("+77011111111", rem.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || paused {
		t.Fatalf("after resume: n=%d paused=%v, want 1/false", n, paused)
	}
}

func TestResumeReminderUnknownIDFails(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeReminder("+77011111111", "nope"); err == nil {
		t.Fatal("expected an error for an unknown reminder id")
	}
}

func TestRemoveReminder(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveReminder("+77011111111", rem.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveReminder("+77011111111", rem.ID); err == nil {
		t.Fatal("removing twice should fail")
	}
}

func TestPersistsAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := s2.FindByPhone("+77011111111")
	if !ok || !e.ConsentHelp {
		t.Fatal("elder did not survive reopening the store")
	}
}

func TestDailySummariesOnlyTodayAndDigestConsent(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)
	if err := s.MarkReminderCalled("+77011111111", rem.ID, now); err != nil {
		t.Fatal(err)
	}
	if sum := s.DailySummaries(now); len(sum) != 0 {
		t.Fatalf("without AreaDigest consent there must be no digest: %+v", sum)
	}
	if err := s.SetConsentArea("+77011111111", AreaDigest, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	sum := s.DailySummaries(now)
	if len(sum) != 1 || len(sum[0].Reminders) != 1 || sum[0].Reminders[0].Missed != 0 {
		t.Fatalf("summary = %+v", sum)
	}
	// Tomorrow it has nothing to report again until handled.
	tomorrow := now.AddDate(0, 0, 1)
	if sum := s.DailySummaries(tomorrow); len(sum) != 0 {
		t.Fatalf("must not carry over to the next day: %+v", sum)
	}
}

func TestDailySummariesShowMissedReminder(t *testing.T) {
	s := &Store{path: t.TempDir() + "/elders.json", key: make([]byte, 32)}
	if _, err := s.Add(testElder("+77011111111")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea("+77011111111", AreaDigest, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder("+77011111111", "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)
	if _, _, err := s.MissedCall("+77011111111", rem.ID, now); err != nil {
		t.Fatal(err)
	}
	sum := s.DailySummaries(now)
	if len(sum) != 1 || sum[0].Reminders[0].Missed != 1 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestHelpersHelper(t *testing.T) {
	e := testElder("+77011111111")
	e.Helpers = []Helper{{Handle: "tg:1", Name: "Рауан"}, {Handle: "wa:2", Name: "Аня"}}
	got := Helpers(e)
	if len(got) != 2 || got[0] != "tg:1" || got[1] != "wa:2" {
		t.Fatalf("Helpers() = %v", got)
	}
}
