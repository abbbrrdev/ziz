package action

import (
	"errors"
	"testing"
	"time"
)

func TestActionsExpireAndProtectOwnerAndAuthor(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	b, actions, err := s.CreateBatch("tgg:1", "tgg:1", "tg:7", "", "options", "Кино", []string{"Дюна", "Аватар"}, []string{"first", "second"})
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
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	b, actions, err := s.CreateBatch("tg:42", "", "", "", "confirm", "Продолжить?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	// Before BindWidget, no widget_query should resolve — the batch isn't
	// attached to any message yet.
	if _, err := s.ResolveWidget(actions[0].ID, "tg:42", 42, 55); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unbound batch err = %v, want forbidden", err)
	}
	if err := s.BindWidget(b.ID, 42, 55, `{"q":"?"}`); err != nil {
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
	if got, ok := s.Batch(b.ID); !ok || got.Kind != "confirm" || got.WidgetData != `{"q":"?"}` {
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

// TestRecentUnansweredDedupesIdenticalUnansweredCard is the regression test
// for a model re-asking show_options on every reply: the same card (same
// signature) for the same scope, still unanswered, within the dedup window,
// must be found — and must stop being found the moment it's answered, after
// the window passes, or for a different scope/signature.
func TestRecentUnansweredDedupesIdenticalUnansweredCard(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	sig := Signature("Кино на вечер", []string{"Дюна", "Аватар"})
	_, actions, err := s.CreateBatch("tg:1", "", "", sig, "options", "Кино на вечер", []string{"Дюна", "Аватар"}, []string{"Дюна в 19:30", "Аватар в 21:00"})
	if err != nil {
		t.Fatal(err)
	}

	if _, dup := s.RecentUnanswered("tg:1", "", "", sig, 30*time.Minute, now); !dup {
		t.Fatal("identical unanswered card within the window must be a duplicate")
	}
	if _, dup := s.RecentUnanswered("tg:1", "", "", Signature("Другое", nil), 30*time.Minute, now); dup {
		t.Fatal("a different signature must not match")
	}
	if _, dup := s.RecentUnanswered("tg:2", "", "", sig, 30*time.Minute, now); dup {
		t.Fatal("a different owner must not match")
	}

	// Answered — no longer a duplicate, even seconds later.
	if _, err := s.Resolve(actions[0].ID, "tg:1", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, dup := s.RecentUnanswered("tg:1", "", "", sig, 30*time.Minute, now.Add(time.Second)); dup {
		t.Fatal("an answered card must not be a duplicate")
	}

	// A fresh, still-unanswered card with the same signature: a duplicate
	// right after creation, but not once the window has passed.
	s.now = func() time.Time { return now.Add(time.Minute) }
	_, _, err = s.CreateBatch("tg:1", "", "", sig, "options", "Кино на вечер", []string{"Дюна", "Аватар"}, []string{"Дюна в 19:30", "Аватар в 21:00"})
	if err != nil {
		t.Fatal(err)
	}
	if _, dup := s.RecentUnanswered("tg:1", "", "", sig, 30*time.Minute, now.Add(2*time.Minute)); !dup {
		t.Fatal("the fresh unanswered card must be a duplicate within the window")
	}
	if _, dup := s.RecentUnanswered("tg:1", "", "", sig, 30*time.Minute, now.Add(32*time.Minute)); dup {
		t.Fatal("outside the dedup window must not match")
	}
}

func TestSignatureIsOrderSensitiveAndStable(t *testing.T) {
	a := Signature("Кино", []string{"Дюна", "Аватар"})
	b := Signature("Кино", []string{"Аватар", "Дюна"})
	c := Signature("Кино", []string{"Дюна", "Аватар"})
	if a == b {
		t.Fatal("order must matter")
	}
	if a != c {
		t.Fatal("same input must give the same signature")
	}
}

func TestSingleButtonBatchIsOneShot(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, actions, err := s.CreateBatch("tg:1", "", "", "", "button", "Скачать файл", []string{"Скачать"}, []string{"скачать файл"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(actions[0].ID, "tg:1", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(actions[0].ID, "tg:1", "", ""); !errors.Is(err, ErrExpired) {
		t.Fatalf("second tap = %v, want ErrExpired", err)
	}
}
