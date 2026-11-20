package mobileapi

import "testing"

func TestUsernameStoreSetAndResolve(t *testing.T) {
	s, err := OpenUsernameStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("XxZbr", "tg:627500744"); err != nil {
		t.Fatal(err)
	}
	// Case-insensitive, "@" optional on lookup.
	if handle, ok := s.Resolve("@xxzbr"); !ok || handle != "tg:627500744" {
		t.Fatalf("handle=%q ok=%v", handle, ok)
	}
	if handle, ok := s.Resolve("xxzbr"); !ok || handle != "tg:627500744" {
		t.Fatalf("bare lookup: handle=%q ok=%v", handle, ok)
	}
	if _, ok := s.Resolve("nobody"); ok {
		t.Fatal("resolved a username that was never set")
	}
}

func TestUsernameStoreUpdatesOnRename(t *testing.T) {
	s, err := OpenUsernameStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("old", "tg:1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("new", "tg:1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Resolve("old"); ok {
		t.Fatal("old username still resolves after a rename")
	}
	if handle, ok := s.Resolve("new"); !ok || handle != "tg:1" {
		t.Fatalf("handle=%q ok=%v", handle, ok)
	}
}

func TestUsernameStoreDeleteOwner(t *testing.T) {
	s, err := OpenUsernameStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("a", "tg:1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("b", "tg:2"); err != nil {
		t.Fatal(err)
	}
	n, err := s.DeleteOwner("tg:1")
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if _, ok := s.Resolve("a"); ok {
		t.Fatal("tg:1's username survived DeleteOwner")
	}
	if _, ok := s.Resolve("b"); !ok {
		t.Fatal("tg:2's username was wrongly removed")
	}
}

func TestUsernameStoreEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenUsernameStore(dir, testKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("rauan", "tg:627500744"); err != nil {
		t.Fatal(err)
	}
	b, err := readAllFilesContaining(dir)
	if err != nil {
		t.Fatal(err)
	}
	if contains(b, "rauan") || contains(b, "627500744") {
		t.Fatal("usernames file on disk contains plaintext")
	}
}

func TestUsernameStorePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	key := testKey()
	s1, err := OpenUsernameStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Set("rauan", "tg:1"); err != nil {
		t.Fatal(err)
	}
	s2, err := OpenUsernameStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if handle, ok := s2.Resolve("rauan"); !ok || handle != "tg:1" {
		t.Fatalf("handle=%q ok=%v", handle, ok)
	}
}
