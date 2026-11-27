package onboarding

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInviteIsOneTimeAndInvalidCodesFail(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	codes, err := s.CreateInvites("tg:operator", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	user, fresh, err := s.Redeem("tg:one", codes[0].Code, 0, now)
	if err != nil || !fresh || user.Source != SourceInvite {
		t.Fatalf("redeem = %#v, fresh=%v, err=%v", user, fresh, err)
	}
	if _, _, err := s.Redeem("tg:two", codes[0].Code, 0, now); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("reused code error = %v", err)
	}
	if _, _, err := s.Redeem("tg:two", "znothing", 0, now); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("invalid code error = %v", err)
	}
	if _, fresh, err = s.Redeem("tg:one", codes[0].Code, 0, now); err != nil || fresh {
		t.Fatalf("known owner spent code again: fresh=%v err=%v", fresh, err)
	}
}

func TestWaitlistApprovesOnceAndUsesRequiredFile(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	entry, added, err := s.JoinWaitlist("telegram", "tg:one", "Аня", "button", now)
	if err != nil || !added || entry.Number != 1 {
		t.Fatalf("join = %#v, added=%v, err=%v", entry, added, err)
	}
	if _, added, err = s.JoinWaitlist("telegram", "tg:one", "Аня", "button", now); err != nil || added {
		t.Fatalf("duplicate join added=%v err=%v", added, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "waitlist.json")); err != nil {
		t.Fatalf("required waitlist file was not written: %v", err)
	}
	user, approved, err := s.Approve(entry.Number, 2, now.Add(time.Hour))
	if err != nil || user.Source != SourceWaitlist || approved.ApprovedAt.IsZero() {
		t.Fatalf("approve = %#v %#v %v", user, approved, err)
	}
	if _, _, err = s.Approve(entry.Number, 2, now); !errors.Is(err, ErrWaitlistRow) {
		t.Fatalf("second approve error = %v", err)
	}
}

func TestOpenAdmissionCapsOneLocalDay(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("test", 6*60*60)
	day := time.Date(2026, 11, 17, 20, 0, 0, 0, time.UTC)
	if _, fresh, allowed, err := s.AdmitOpen("tg:one", 1, loc, 0, day); err != nil || !fresh || !allowed {
		t.Fatalf("first open admission: fresh=%v allowed=%v err=%v", fresh, allowed, err)
	}
	if _, _, allowed, err := s.AdmitOpen("tg:two", 1, loc, 0, day); err != nil || allowed {
		t.Fatalf("cap: allowed=%v err=%v", allowed, err)
	}
	if _, fresh, allowed, err := s.AdmitOpen("tg:two", 1, loc, 0, day.Add(24*time.Hour)); err != nil || !fresh || !allowed {
		t.Fatalf("next day: fresh=%v allowed=%v err=%v", fresh, allowed, err)
	}
}

func TestPrivacyAndLegacyLifecycle(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	legacy, err := s.Legacy("tg:old", "v1", now)
	if err != nil || legacy.WelcomeAt.IsZero() || legacy.PrivacyConsentAt.IsZero() {
		t.Fatalf("legacy=%#v err=%v", legacy, err)
	}
	codes, _ := s.CreateInvites("tg:op", 1, now)
	if _, _, err = s.Redeem("tg:new", codes[0].Code, 0, now); err != nil {
		t.Fatal(err)
	}
	if err = s.MarkWelcome("tg:new", "v1", now); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordConsent("tg:new", "v1", now); err != nil {
		t.Fatal(err)
	}
	if err = s.UpdatePrivacyVersion("tg:new", "v2", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	user, _ := s.User("tg:new")
	if user.PrivacyVersion != "v2" || user.PrivacyConsentAt.IsZero() {
		t.Fatalf("privacy=%#v", user)
	}
}
