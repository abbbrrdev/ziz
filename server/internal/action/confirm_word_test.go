package action

import (
	"errors"
	"testing"
	"time"
)

func TestResolveWordMatchesPayloadRegardlessOfOrder(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	// "Нет" listed first, "Да" second — ResolveWord must still find "да" by
	// its stored Payload, not by assuming index 0 is always "Да".
	_, _, err = s.CreateBatch("tg:1", "", "", "", "confirm", "Отправить?", []string{"Нет", "Да"}, []string{"нет", "да"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ResolveWord("tg:1", "", "", "Да")
	if err != nil || got.Payload != "да" {
		t.Fatalf("ResolveWord(Да) = %#v, %v", got, err)
	}
}

func TestResolveWordNoWord(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.CreateBatch("tg:1", "", "", "", "confirm", "Отправить?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWord("tg:1", "", "", "привет"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unrelated text err = %v, want ErrNotFound", err)
	}
}

func TestResolveWordIgnoresNonConfirmBatch(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	// An ordinary options card (not confirm/button_confirm) must never be
	// resolved by a stray "да".
	_, _, err = s.CreateBatch("tg:1", "", "", "", "options", "Кино", []string{"Дюна", "Аватар"}, []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWord("tg:1", "", "", "да"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("options batch err = %v, want ErrNotFound", err)
	}
}

func TestResolveWordScopesByOwnerGroupAuthor(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.CreateBatch("tgg:1", "tgg:1", "tg:7", "", "confirm", "Написать?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWord("tgg:1", "tgg:1", "tg:8", "да"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other author err = %v, want ErrNotFound (not found among their own batches)", err)
	}
	if got, err := s.ResolveWord("tgg:1", "tgg:1", "tg:7", "да"); err != nil || got.Payload != "да" {
		t.Fatalf("right author: got=%#v err=%v", got, err)
	}
}

func TestResolveWordExpiredBatch(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	_, _, err = s.CreateBatch("tg:1", "", "", "", "confirm", "Отправить?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now.Add(24*time.Hour + time.Second) }
	if _, err := s.ResolveWord("tg:1", "", "", "да"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired batch err = %v, want ErrNotFound", err)
	}
}

func TestResolveWordOneShot(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.CreateBatch("tg:1", "", "", "", "button_confirm", "Отправить?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWord("tg:1", "", "", "да"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWord("tg:1", "", "", "да"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replay err = %v, want ErrNotFound (already answered)", err)
	}
}

func TestCancelMakesBatchExpired(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	b, actions, err := s.CreateBatch("tg:1", "", "", "", "button_confirm", "Отправить A?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(actions[0].ID, "tg:1", "", ""); !errors.Is(err, ErrExpired) {
		t.Fatalf("resolving a cancelled batch's button = %v, want ErrExpired", err)
	}
	if _, err := s.ResolveWord("tg:1", "", "", "да"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ResolveWord on a cancelled batch = %v, want ErrNotFound", err)
	}
}

func TestCancelNotFound(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCancelIsIdempotent(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.CreateBatch("tg:1", "", "", "", "button_confirm", "Отправить?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(b.ID); err != nil {
		t.Fatalf("second cancel: %v", err)
	}
}
