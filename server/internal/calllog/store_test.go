package calllog

import (
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestEncryptedPersistenceAndOwnerDeletion(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{42}, 32)
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := s.Add("owner", Entry{Text: "private transcript"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path("owner"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("private transcript")) || bytes.Contains(data, []byte("owner")) {
		t.Fatal("plaintext in disk file")
	}
	s, err = Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.List("owner")
	if err != nil || len(entries) != 1 || !reflect.DeepEqual(entries[0], entry) {
		t.Fatalf("reopen: %#v, %v", entries, err)
	}
	if err := s.Delete("other", entry.ID); err != nil {
		t.Fatal(err)
	}
	entries, err = s.List("owner")
	if err != nil || len(entries) != 1 {
		t.Fatalf("cross-owner delete: %#v, %v", entries, err)
	}
	if err := s.Delete("owner", entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("owner")); !os.IsNotExist(err) {
		t.Fatalf("file remains: %v", err)
	}
}

func TestExpirationCleanup(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, err := s.Add("a", Entry{Text: "old"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Retention - time.Second)
	if _, err := s.Add("b", Entry{Text: "new"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	if err := s.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("a")); !os.IsNotExist(err) {
		t.Fatalf("expired file remains: %v", err)
	}
	entries, err := s.List("b")
	if err != nil || len(entries) != 1 {
		t.Fatalf("new entry: %#v, %v", entries, err)
	}
}

func TestRejectsMissingOrWrongKey(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir, nil); err == nil {
		t.Fatal("missing key accepted")
	}
	s, err := Open(dir, bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("a", Entry{Text: "private"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, bytes.Repeat([]byte{2}, 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestDeleteOwner(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("a", Entry{Text: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("a", Entry{Text: "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("b", Entry{Text: "other"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOwner("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOwner("a"); err != nil {
		t.Fatalf("missing owner: %v", err)
	}
	entries, err := s.List("a")
	if err != nil || len(entries) != 0 {
		t.Fatalf("deleted owner: %#v, %v", entries, err)
	}
	entries, err = s.List("b")
	if err != nil || len(entries) != 1 {
		t.Fatalf("other owner: %#v, %v", entries, err)
	}
	if err := s.DeleteOwner(""); err == nil {
		t.Fatal("empty owner accepted")
	}
}

func TestAudioEncryptedRetainedAndDeleted(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{4}, 32)
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	wav := []byte("RIFF-private-recording-WAVE")
	if _, err := s.Add("owner", Entry{Text: "transcript", AudioWAV: wav}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.path("owner"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, wav) || bytes.Contains(raw, []byte("UklGRi1wcml2YXRlLXJlY29yZGluZy1XQVZF")) {
		t.Fatal("audio exposed on disk")
	}
	s, err = Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.List("owner")
	if err != nil || len(entries) != 1 || !bytes.Equal(entries[0].AudioWAV, wav) {
		t.Fatalf("audio did not survive restart: %v", err)
	}
	if err := s.DeleteOwner("owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("owner")); !os.IsNotExist(err) {
		t.Fatalf("audio file remains: %v", err)
	}
}

func TestAudioLimitAndExpiration(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, err := s.Add("owner", Entry{Text: "large", AudioWAV: make([]byte, MaxAudioBytes+1)}); err == nil {
		t.Fatal("oversize audio accepted")
	}
	if _, err := s.Add("owner", Entry{Text: "recording", AudioWAV: []byte("RIFF audio")}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Retention)
	if err := s.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("owner")); !os.IsNotExist(err) {
		t.Fatalf("expired audio remains: %v", err)
	}
}
