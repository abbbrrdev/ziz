package mobileapi

import (
	"testing"
	"time"
)

func TestJournalAppendAndList(t *testing.T) {
	j, err := OpenJournal(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if err := j.Append("tg:1", JournalEntry{Role: "user", Channel: "telegram", Text: "привет", At: now}); err != nil {
		t.Fatal(err)
	}
	if err := j.Append("tg:1", JournalEntry{Role: "assistant", Channel: "telegram", Text: "привет!", At: now}); err != nil {
		t.Fatal(err)
	}
	entries, err := j.List("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Text != "привет" || entries[1].Text != "привет!" {
		t.Fatalf("entries = %#v", entries)
	}
	// A different person's journal stays empty.
	other, err := j.List("tg:2")
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 0 {
		t.Fatalf("other = %#v", other)
	}
}

func TestJournalTrimsToMax(t *testing.T) {
	j, err := OpenJournal(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for i := 0; i < JournalMax+10; i++ {
		if err := j.Append("tg:1", JournalEntry{Role: "user", Text: "msg", At: now}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := j.List("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != JournalMax {
		t.Fatalf("len = %d, want %d", len(entries), JournalMax)
	}
}

func TestJournalDeleteOwner(t *testing.T) {
	j, err := OpenJournal(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Append("tg:1", JournalEntry{Role: "user", Text: "hi", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	n, err := j.DeleteOwner("tg:1")
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	entries, err := j.List("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries survived delete: %#v", entries)
	}
	if n, err := j.DeleteOwner("tg:1"); err != nil || n != 0 {
		t.Fatalf("second delete: n=%d err=%v", n, err)
	}
}

func TestJournalEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir, testKey())
	if err != nil {
		t.Fatal(err)
	}
	const secret = "очень личный текст про здоровье"
	if err := j.Append("tg:1", JournalEntry{Role: "user", Text: secret, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b, err := readAllFilesContaining(dir)
	if err != nil {
		t.Fatal(err)
	}
	if contains(b, secret) {
		t.Fatal("journal file on disk contains plaintext message")
	}
}
