package shortlink

import "testing"

func TestCreateAndResolveRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	long := "https://2gis.kz/geo/71.446,51.1801"
	id, err := s.Create(long)
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("empty id")
	}
	got, ok := s.Resolve(id)
	if !ok || got != long {
		t.Fatalf("Resolve = %q, %v, want %q", got, ok, long)
	}
	if _, ok := s.Resolve("nope"); ok {
		t.Fatal("unknown id must not resolve")
	}
}

// TestCreateRejectsDisallowedURLs is the safety test for the allowlist: a
// shortlink may only ever point at a map service Ziz itself builds a URL
// for, never an arbitrary model- or person-supplied address.
func TestCreateRejectsDisallowedURLs(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"http://2gis.kz/geo/1,2",       // not https
		"https://evil.example.com/geo", // not an allowed host
		"https://2gis.kz.evil.com/geo", // lookalike host
		"not a url",
	} {
		if _, err := s.Create(bad); err == nil {
			t.Fatalf("Create(%q) should have been rejected", bad)
		}
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s1, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := s1.Create("https://maps.google.com/?q=51.18,71.44")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s2.Resolve(id); !ok || got != "https://maps.google.com/?q=51.18,71.44" {
		t.Fatalf("Resolve after reopen = %q, %v", got, ok)
	}
}
