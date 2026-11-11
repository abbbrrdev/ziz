package connector

import (
	"context"
	"os"
	"strings"
	"testing"
)

func key() []byte { return []byte("12345678901234567890123456789012") }
func TestEncryptedAndIsolated(t *testing.T) {
	d := t.TempDir()
	s, e := Open(d, key())
	if e != nil {
		t.Fatal(e)
	}
	s.rows = append(s.rows, Connector{Owner: "a", Name: "x", URL: "https://example.com/mcp", Auth: "bearer", Token: "access-secret", RefreshToken: "refresh-secret"})
	if e = s.saveLocked(); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(d + "/connectors.json")
	if strings.Contains(string(b), "access-secret") || strings.Contains(string(b), "refresh-secret") {
		t.Fatal("plaintext OAuth token")
	}
	s, e = Open(d, key())
	if e != nil {
		t.Fatal(e)
	}
	if len(s.List("b")) != 0 || len(s.List("a")) != 1 {
		t.Fatal("owner isolation")
	}
}
func TestSafeURLRejectsPrivate(t *testing.T) {
	if e := SafeURL(context.Background(), "http://example.com"); e == nil {
		t.Fatal("http accepted")
	}
	if e := SafeURL(context.Background(), "https://127.0.0.1/x"); e == nil {
		t.Fatal("loopback accepted")
	}
}

func TestAuthorizationMetadataURLUsesRFC8414PathInsertion(t *testing.T) {
	u, err := authorizationMetadataURL("https://github.com/login/oauth")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://github.com/.well-known/oauth-authorization-server/login/oauth"; u != want {
		t.Fatalf("metadata URL = %q, want %q", u, want)
	}
}
