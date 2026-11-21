package platonus

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func key() []byte { return []byte("12345678901234567890123456789012") }

// setDirect bypasses Set's netguard DNS check — this package's tests must not
// depend on real DNS/network access; URL validation itself is covered by
// TestSetRejectsPrivateURL, which only needs a scheme/loopback check.
func setDirect(t *testing.T, s *Store, owner, rawURL, email, password string) {
	t.Helper()
	s.mu.Lock()
	s.rows = append(s.rows, Credential{Owner: owner, URL: rawURL, Email: email, Password: password, Added: time.Now()})
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSetEncryptsPasswordAtRest(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d, key())
	if err != nil {
		t.Fatal(err)
	}
	setDirect(t, s, "tg:1", "https://sdu.platonus.kz/login", "a@sdu.kz", "secret-pass")
	b, _ := os.ReadFile(d + "/platonus.json")
	if strings.Contains(string(b), "secret-pass") {
		t.Fatal("plaintext password on disk")
	}

	s, err = Open(d, key())
	if err != nil {
		t.Fatal(err)
	}
	c, ok := s.Get("tg:1")
	if !ok || c.Password != "secret-pass" {
		t.Fatalf("round trip failed: ok=%v password=%q", ok, c.Password)
	}
	if status, _ := s.Status("tg:1"); status.Password != "" {
		t.Fatal("Status must never return the password")
	}
}

func TestSetRejectsPrivateURL(t *testing.T) {
	s, err := Open(t.TempDir(), key())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(context.Background(), "tg:1", "http://sdu.platonus.kz/login", "a@sdu.kz", "p"); err == nil {
		t.Fatal("plain http accepted")
	}
	if _, err := s.Set(context.Background(), "tg:1", "https://127.0.0.1/login", "a@sdu.kz", "p"); err == nil {
		t.Fatal("loopback URL accepted")
	}
}

func TestOwnerIsolation(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d, key())
	if err != nil {
		t.Fatal(err)
	}
	setDirect(t, s, "tg:1", "https://sdu.platonus.kz/login", "a@sdu.kz", "p1")
	if _, ok := s.Get("tg:2"); ok {
		t.Fatal("owner isolation broken")
	}
}

func TestMarkCheckedDetectsChange(t *testing.T) {
	s, err := Open(t.TempDir(), key())
	if err != nil {
		t.Fatal(err)
	}
	setDirect(t, s, "tg:1", "https://sdu.platonus.kz/login", "a@sdu.kz", "p1")
	changed, err := s.MarkChecked("tg:1", "hash-1", "summary", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("first check must not report a change")
	}
	changed, err = s.MarkChecked("tg:1", "hash-2", "summary", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("different snapshot hash must report a change")
	}
	changed, err = s.MarkChecked("tg:1", "hash-2", "summary", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("same snapshot hash must not report a change")
	}
}

func TestClearRemovesCredential(t *testing.T) {
	s, err := Open(t.TempDir(), key())
	if err != nil {
		t.Fatal(err)
	}
	setDirect(t, s, "tg:1", "https://sdu.platonus.kz/login", "a@sdu.kz", "p1")
	removed, err := s.Clear("tg:1")
	if err != nil || !removed {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
	if _, ok := s.Get("tg:1"); ok {
		t.Fatal("credential still present after Clear")
	}
	removed, err = s.Clear("tg:1")
	if err != nil || removed {
		t.Fatalf("second Clear: removed=%v err=%v, want false/nil", removed, err)
	}
}
