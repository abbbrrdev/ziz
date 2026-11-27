package usage

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptLegacyMonthlyFile(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "usage")
	if err := os.Mkdir(d, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, "2026-01.jsonl")
	legacy := []byte("{\"feature\":\"secret-feature\"}\n")
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	r, err := Open(dir, Options{SecretKey: key})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("secret-feature")) {
		t.Fatal("usage remains plaintext")
	}
	got, err := r.readMonthBytes(path)
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatalf("migration lost data: %v", err)
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if _, err := Open(dir, Options{SecretKey: wrong}); err == nil {
		t.Fatal("wrong key accepted")
	}
}
