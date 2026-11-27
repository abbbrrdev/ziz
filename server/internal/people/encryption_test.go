package people

import (
	"bytes"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEncryptedMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people.json")
	key := []byte("01234567890123456789012345678901")
	original := []byte(`{"people":[{"owner":"tg:1","name":"Alice","birthday":"01-01"}]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, nil); err == nil {
		t.Fatal("missing key accepted")
	}
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List("tg:1")) != 1 {
		t.Fatal("migration lost data")
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("Alice")) {
		t.Fatal("plaintext remains")
	}
	backup, err := crypt.LoadBytes(filepath.Join(crypt.PreEncryptBackupDir(dir, time.Now()), "people.json.enc"), key, "backup/people")
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatal("backup mismatch")
	}
	if _, err = Open(dir, key); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(dir, []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")); err == nil {
		t.Fatal("wrong key accepted")
	}
}
