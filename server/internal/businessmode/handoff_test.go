package businessmode

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestHandoffPersistenceIsolationAndResume(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{42}, 32)
	profiles, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{{OwnerID: 1, ConnectionID: "one", Name: "One", Permission: None}, {OwnerID: 2, ConnectionID: "two", Name: "Two", Permission: None}} {
		if err := profiles.Put(p.OwnerID, p); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenHandoffs(dir, key, profiles)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.Ununderstood(1, "one", 10); err != nil || st.HandedOff || st.Ununderstood != 1 {
		t.Fatalf("first: %+v %v", st, err)
	}
	if st, err := s.Ununderstood(1, "one", 10); err != nil || !st.HandedOff {
		t.Fatalf("second: %+v %v", st, err)
	}
	called := false
	if err := s.WithActive(1, "one", 10, func() error { called = true; return nil }); !errors.Is(err, ErrHandedOff) || called {
		t.Fatal("handed off chat sent")
	}
	if err := s.WithActive(2, "two", 10, func() error { called = true; return nil }); err != nil || !called {
		t.Fatal("other company blocked")
	}
	if _, err := s.Resume(2, "one", 10); err == nil {
		t.Fatal("another owner resumed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "business_handoffs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("one")) {
		t.Fatal("plaintext company stored")
	}
	s, err = OpenHandoffs(dir, key, profiles)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.State(1, "one", 10); err != nil || !st.HandedOff || st.Ununderstood != 2 {
		t.Fatalf("reopen: %+v %v", st, err)
	}
	if _, err := s.Resume(1, "one", 10); err != nil {
		t.Fatal(err)
	}
	if err := s.WithActive(1, "one", 10, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCompany(1, "one"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.State(1, "one", 10); st != (HandoffState{}) {
		t.Fatal("state not deleted")
	}
}
