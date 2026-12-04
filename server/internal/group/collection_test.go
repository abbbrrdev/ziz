package group

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCollectionLifecycleAndEncryptedPersistence(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{1}, 32)
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c, err := s.CreateCollection("group-a", "owner", "owner", "", "Подарок", 5000, []string{"Аня", "Бек"}, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.MarkCollection("group-a", c.ID, Author{ID: "other", Name: "Бек"}, "Аня"); err == nil {
		t.Fatal("other participant marked someone else")
	}
	if _, err = s.MarkCollection("group-b", c.ID, Author{ID: "owner"}, "Аня"); err == nil {
		t.Fatal("cross-group access")
	}
	if _, err = s.MarkCollection("group-a", c.ID, Author{ID: "anya", Name: "Аня"}, ""); err != nil {
		t.Fatal(err)
	}
	names, err := s.ReserveCollectionReminders("group-a", c.ID, "owner", now)
	if err != nil || len(names) != 1 || names[0] != "Бек" {
		t.Fatalf("%v %v", names, err)
	}
	names, err = s.ReserveCollectionReminders("group-a", c.ID, "owner", now.Add(time.Hour))
	if err != nil || len(names) != 0 {
		t.Fatalf("duplicate reminder: %v %v", names, err)
	}
	s, err = Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	names, err = s.ReserveCollectionReminders("group-a", c.ID, "owner", now.Add(24*time.Hour))
	if err != nil || len(names) != 1 {
		t.Fatalf("after restart: %v %v", names, err)
	}
	if _, err = s.MarkCollectionMember("group-a", c.ID, "owner", Author{ID: "bek", Name: "Бек"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloseCollection("group-a", c.ID, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.MarkCollection("group-a", c.ID, Author{ID: "anya", Name: "Аня"}, ""); err == nil {
		t.Fatal("closed collection changed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "groups.json"))
	if err != nil || bytes.Contains(data, []byte("Подарок")) || bytes.Contains(data, []byte("Бек")) {
		t.Fatal("collection not encrypted", err)
	}
}
func TestCollectionRemindersRequireOptIn(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCollection("g", "owner", "owner", "", "Сбор", 1000, []string{"Аня"}, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReserveCollectionReminders("g", c.ID, "owner", time.Now()); err == nil {
		t.Fatal("reminders without opt-in")
	}
}

func TestCollectionRecipientAndPaymentData(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err = s.CreateCollection("g", "creator", "recipient", "", "Карта 1234 5678 1234 5678", 100, []string{"Аня"}, false, now); err == nil {
		t.Fatal("accepted card number")
	}
	c, err := s.CreateCollection("g", "creator", "recipient", "", "Подарок", 100, []string{"Аня"}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.MarkCollection("g", c.ID, Author{ID: "creator"}, "Аня"); err == nil {
		t.Fatal("creator is not recipient")
	}
	if _, err = s.MarkCollectionMember("g", c.ID, "recipient", Author{ID: "anya", Name: "Аня"}); err != nil {
		t.Fatal(err)
	}
}
