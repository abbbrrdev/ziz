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

func TestResolveWidgetChecksOwnerExpiryAndExactMessage(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	b, actions, err := s.CreateBatch("tg:42", "", "", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	// Before BindWidget, no widget_query should resolve — the batch isn't
	// attached to any message yet.
	if _, err := s.ResolveWidget(actions[0].ID, "tg:42", 42, 55); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unbound batch err = %v, want forbidden", err)
	}
	if err := s.BindWidget(b.ID, 42, 55, "confirm", `{"q":"?"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWidget(actions[0].ID, "tg:999", 42, 55); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong owner err = %v, want forbidden", err)
	}
	if _, err := s.ResolveWidget(actions[0].ID, "tg:42", 42, 999); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong message id err = %v, want forbidden", err)
	}
	if got, err := s.ResolveWidget(actions[0].ID, "tg:42", 42, 55); err != nil || got.Payload != "да" {
		t.Fatalf("ResolveWidget = %#v, %v", got, err)
	}
	if got, ok := s.Batch(b.ID); !ok || got.WidgetKind != "confirm" || got.WidgetData != `{"q":"?"}` {
		t.Fatalf("Batch = %#v, %v", got, ok)
	}
	if err := s.UpdateWidgetData(b.ID, `{"q":"?","d":"yes"}`); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Batch(b.ID); got.WidgetData != `{"q":"?","d":"yes"}` {
		t.Fatalf("WidgetData after update = %q", got.WidgetData)
	}
	now = now.Add(24*time.Hour + time.Second)
	if _, err := s.ResolveWidget(actions[0].ID, "tg:42", 42, 55); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired err = %v, want expired", err)
	}
}
