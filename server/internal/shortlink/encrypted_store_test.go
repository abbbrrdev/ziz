package shortlink

import (
	"encoding/json"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncryptedStoreMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shortlinks.json")
	legacy := []byte(`{"links":{"id":"https://maps.google.com/?q=1,2"}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	key := []byte("01234567890123456789012345678901")
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Ciphertext string `json:"ciphertext"`
	}
	if err := json.Unmarshal(data, &env); err != nil || !strings.HasPrefix(env.Ciphertext, "ziz2:") {
		t.Fatalf("expected encrypted envelope: %v", err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, ".encrypted-backup-*", "shortlinks.json.enc"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("missing backup: %v", err)
	}
	saved, err := crypt.LoadBytes(backups[0], key, "backup/shortlink")
	if err != nil || string(saved) != string(legacy) {
		t.Fatal("backup differs")
	}
	key = []byte("11234567890123456789012345678901")
	if _, err := Open(dir, key); err == nil {
		t.Fatal("wrong key accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatal("encrypted file changed")
	}
	key = nil
	if _, err := Open(dir, key); err == nil {
		t.Fatal("missing key accepted")
	}
}
