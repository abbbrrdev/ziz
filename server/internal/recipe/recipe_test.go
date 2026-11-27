package recipe

import (
	"testing"
	"time"
)

func TestParseScheduleRussian(t *testing.T) {
	cases := []struct {
		raw, every          string
		hour, minute, hours int
		day                 time.Weekday
	}{
		{"каждый день 08:00", "daily", 8, 0, 0, 0},
		{"пт 18:00", "weekly", 18, 0, 0, time.Friday},
		{"каждые 2 часа", "hourly", 0, 0, 2, 0},
	}
	for _, tc := range cases {
		got, err := ParseSchedule(tc.raw)
		if err != nil {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if got.Every != tc.every || got.Hour != tc.hour || got.Minute != tc.minute || got.Hours != tc.hours {
			t.Fatalf("%q: %+v", tc.raw, got)
		}
		if tc.every == "weekly" && (len(got.Weekdays) != 1 || got.Weekdays[0] != tc.day) {
			t.Fatalf("%q: %+v", tc.raw, got)
		}
	}
}

func TestDueUsesLocalTimeAndRunsOnce(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	now := time.Date(2026, 11, 10, 8, 0, 0, 0, loc)
	tg := Trigger{Kind: "schedule", Every: "daily", Hour: 8}
	if !tg.Due(now.UTC(), loc, time.Time{}) {
		t.Fatal("daily recipe should be due in local timezone")
	}
	if tg.Due(now.UTC(), loc, now.Add(-time.Minute)) {
		t.Fatal("recipe ran less than an hour ago")
	}
}

func TestFailureDisablesAfterThree(t *testing.T) {
	s, err := Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Create(Recipe{Owner: "u", Title: "x", Instruction: "x", Enabled: true, Trigger: Trigger{Kind: "schedule", Every: "daily", Hour: 8}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r, err = s.Finish(r.ID, time.Now(), assertErr{})
		if err != nil {
			t.Fatal(err)
		}
	}
	if r.Enabled || r.Fails != 3 {
		t.Fatalf("recipe must be disabled: %+v", r)
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "boom" }

func TestShareImportDoesNotLeakOwner(t *testing.T) {
	s, _ := Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	r, _ := s.Create(Recipe{Owner: "author", Title: "Private", Instruction: "only instruction", Trigger: Trigger{Kind: "event", Event: "reminder"}})
	r, _ = s.Share("author", r.ID)
	x, err := s.ByCode(r.ShareCode)
	if err != nil {
		t.Fatal(err)
	}
	if x.Owner != "" || x.ID != "" || x.ShareCode != "" || x.Title != "Private" {
		t.Fatalf("leaked author data: %+v", x)
	}
	copy, err := s.Create(Recipe{Owner: "friend", Title: x.Title, Instruction: x.Instruction, Trigger: x.Trigger})
	if err != nil {
		t.Fatal(err)
	}
	if copy.Enabled {
		t.Fatal("imported recipe must stay disabled")
	}
}
