package action

import (
	"errors"
	"testing"
	"time"
)

func TestActionsExpireAndProtectOwnerAndAuthor(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	b, actions, err := s.CreateBatch("tgg:1", "tgg:1", "tg:7", []string{"Дюна", "Аватар"}, []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(actions[0].ID) > 64 {
		t.Fatalf("callback action too long: %d", len(actions[0].ID))
	}
	if _, err := s.Resolve(actions[0].ID, "tgg:1", "tgg:1", "tg:8"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other author err = %v, want forbidden", err)
	}
	if got, err := s.Resolve(actions[0].ID, "tgg:1", "tgg:1", "tg:7"); err != nil || got.Payload != "first" {
		t.Fatalf("Resolve = %#v, %v", got, err)
	}
	if err := s.BindNativePoll(b.ID, "poll-1"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ResolveNumber("tgg:1", "tgg:1", "tg:7", "2"); err != nil || got.Payload != "second" {
		t.Fatalf("ResolveNumber = %#v, %v", got, err)
	}
	now = now.Add(24*time.Hour + time.Second)
	if _, err := s.Resolve(actions[0].ID, "tgg:1", "tgg:1", "tg:7"); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired err = %v, want expired", err)
	}
}
