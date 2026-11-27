package store

import (
	"testing"
	"time"
)

var testKey = []byte("01234567890123456789012345678901")

func TestBriefingTimeAndDue(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")

	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetBriefingTime("u2", "not-a-time"); err == nil {
		t.Fatal("expected error for bad time")
	}

	before := time.Date(2026, 11, 5, 7, 59, 0, 0, loc)
	if due := st.DueBriefings(before); len(due) != 0 {
		t.Fatalf("not due yet: %+v", due)
	}

	after := time.Date(2026, 11, 5, 8, 5, 0, 0, loc)
	due := st.DueBriefings(after)
	if len(due) != 1 || due[0].Handle != "u1" {
		t.Fatalf("due: %+v", due)
	}
	if due[0].Late < 4*time.Minute || due[0].Late > 6*time.Minute {
		t.Fatalf("late = %v, want ~5m", due[0].Late)
	}

	if err := st.MarkBriefingSent("u1", after.Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	if due := st.DueBriefings(after); len(due) != 0 {
		t.Fatalf("already sent today: %+v", due)
	}
	// Next day it's due again.
	tomorrow := after.AddDate(0, 0, 1)
	if due := st.DueBriefings(tomorrow); len(due) != 1 {
		t.Fatalf("due next day: %+v", due)
	}
}

func TestSetBriefingOff(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetBriefingTime("u1", ""); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	if due := st.DueBriefings(time.Date(2026, 11, 5, 9, 0, 0, 0, loc)); len(due) != 0 {
		t.Fatalf("turned off, must not be due: %+v", due)
	}
}

func TestBriefingOffered(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if u := st.User("u1", 0); u.BriefingOffered {
		t.Fatal("should start false")
	}
	if err := st.MarkBriefingOffered("u1"); err != nil {
		t.Fatal(err)
	}
	if u := st.User("u1", 0); !u.BriefingOffered {
		t.Fatal("should be marked offered")
	}
}

func TestProactiveDefaultsOn(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if !st.User("u1", 0).ProactiveEnabled() {
		t.Fatal("proactive messages should be on by default")
	}
	if err := st.SetProactive("u1", false); err != nil {
		t.Fatal(err)
	}
	if st.User("u1", 0).ProactiveEnabled() {
		t.Fatal("should be off after opting out")
	}
	if err := st.SetProactive("u1", true); err != nil {
		t.Fatal(err)
	}
	if !st.User("u1", 0).ProactiveEnabled() {
		t.Fatal("should be back on")
	}
}

func TestAllowProactiveDailyLimit(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	today := "2026-11-12"
	for i := 0; i < 3; i++ {
		if !st.AllowProactive("u1", today, 3) {
			t.Fatalf("message %d should be allowed", i)
		}
		if err := st.MarkProactiveSent("u1", today); err != nil {
			t.Fatal(err)
		}
	}
	if st.AllowProactive("u1", today, 3) {
		t.Fatal("4th message should be blocked by the daily limit")
	}
	tomorrow := "2026-11-13"
	if !st.AllowProactive("u1", tomorrow, 3) {
		t.Fatal("limit should reset on a new day")
	}
}

func TestSetPhoneAndFindByPhone(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	norm, err := st.SetPhone("tg:1", "8 701 123-45-67")
	if err != nil || norm != "+77011234567" {
		t.Fatalf("norm = %q, err = %v", norm, err)
	}
	if h, ok := st.FindByPhone("+77011234567"); !ok || h != "tg:1" {
		t.Fatalf("FindByPhone exact = %q %v", h, ok)
	}
	if h, ok := st.FindByPhone("87011234567"); !ok || h != "tg:1" {
		t.Fatalf("FindByPhone local format = %q %v", h, ok)
	}
	if _, ok := st.FindByPhone("+77011234999"); ok {
		t.Fatal("unregistered number should not match")
	}
	if _, err := st.SetPhone("tg:2", "не номер"); err == nil {
		t.Fatal("garbage input should be rejected")
	}
}

func TestAllowCallTodayDailyLimit(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	today := "2026-11-12"
	for i := 0; i < 2; i++ {
		if !st.AllowCallToday("u1", today, 2) {
			t.Fatalf("call %d should be allowed", i)
		}
		if err := st.MarkCallSent("u1", today); err != nil {
			t.Fatal(err)
		}
	}
	if st.AllowCallToday("u1", today, 2) {
		t.Fatal("3rd call should be blocked by the daily limit")
	}
	tomorrow := "2026-11-13"
	if !st.AllowCallToday("u1", tomorrow, 2) {
		t.Fatal("limit should reset on a new day")
	}
}
