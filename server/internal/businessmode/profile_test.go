package businessmode

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestProfilesEncryptedAndIsolated(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{3}, 32)
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	p := Profile{OwnerID: 1, ConnectionID: "one", Name: "private salon", Permission: Book, AltegioToken: "secret-company-token", Services: []Service{{Name: "haircut"}}}
	if err = s.Put(1, p); err != nil {
		t.Fatal(err)
	}
	if err = s.Put(2, Profile{OwnerID: 2, ConnectionID: "two", Name: "another", Permission: None}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(2, "one"); ok {
		t.Fatal("other owner read profile")
	}
	if err = s.Put(2, Profile{OwnerID: 2, ConnectionID: "one", Name: "stolen", Permission: None}); err == nil {
		t.Fatal("other owner replaced profile")
	}
	got, _ := s.Get(1, "one")
	got.Services[0].Name = "changed"
	got, _ = s.Get(1, "one")
	if got.Services[0].Name != "haircut" {
		t.Fatal("returned mutable state")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "business_mode.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("secret-company-token")) || bytes.Contains(raw, []byte("private salon")) {
		t.Fatal("plaintext on disk")
	}
	if err = s.Delete(2, "one"); err == nil {
		t.Fatal("other owner deleted profile")
	}
	if err = s.Delete(1, "one"); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(1, "one"); ok {
		t.Fatal("deleted profile survived restart")
	}
	if _, ok := s.Get(2, "two"); !ok {
		t.Fatal("other company removed")
	}
}
func TestPermissions(t *testing.T) {
	for _, tc := range []struct {
		p                        Permission
		book, reschedule, cancel bool
	}{{None, false, false, false}, {Book, true, false, false}, {Reschedule, true, true, false}, {Cancel, true, true, true}, {"invalid", false, false, false}} {
		if tc.p.Allows("book") != tc.book || tc.p.Allows("reschedule") != tc.reschedule || tc.p.Allows("cancel") != tc.cancel || tc.p.Allows("payment") {
			t.Fatalf("unexpected rights for %q", tc.p)
		}
	}
}
