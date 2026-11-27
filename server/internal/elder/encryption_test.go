package elder

import (
	"bytes"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEncryptionMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "elders.json")
	original := []byte("{\"elders\":[{\"phone\":\"+77001234567\",\"name\":\"Private Name\"}]}")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{42}, 32)
	if _, err := Open(dir, nil); err == nil {
		t.Fatal("missing key accepted")
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, []byte("Private Name")) {
		t.Fatal("plaintext in encrypted file")
	}
	backup, err := crypt.LoadBytes(filepath.Join(crypt.PreEncryptBackupDir(dir, time.Now()), "elders.json.enc"), key, "backup/elder")
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatalf("backup mismatch: %v", err)
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, bytes.Repeat([]byte{43}, 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, encrypted) {
		t.Fatal("encrypted file changed on reopen")
	}
}
