package photoedit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptedMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo_edit.json")
	key := make([]byte, 32)
	legacy := []byte("{\"owners\":{\"secret-owner\":{\"date\":\"today\",\"count\":1}}}")
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("secret-")) || !bytes.Contains(b, []byte("ziz2:")) {
		t.Fatal("migration did not encrypt")
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	key[0] = 1
	if _, err := Open(dir, key); err == nil {
		t.Fatal("wrong key accepted")
	}
}
