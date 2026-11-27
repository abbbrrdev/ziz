package mydata

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveIndexEncryptionMigration(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "my-data")
	if err := os.Mkdir(d, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, "archives.json")
	legacy := []byte(`{"archives":{"bearer-secret":{"owner":"private-person","filename":"test.zip","expires_at":"2099-01-01T00:00:00Z"}}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("private-person")) || bytes.Contains(b, []byte("bearer-secret")) {
		t.Fatal("index remains plaintext")
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if _, err := Open(dir, wrong); err == nil {
		t.Fatal("wrong key accepted")
	}
}
