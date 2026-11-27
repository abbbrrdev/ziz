package browserbase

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
	path := filepath.Join(dir, "browserbase-limits.json")
	legacy := []byte(`{"2026-01-01":{"hash":1}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	key := []byte("01234567890123456789012345678901")
	if _, err := openDailyLimits(dir, nil, key); err != nil {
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
	backups, err := filepath.Glob(filepath.Join(dir, ".encrypted-backup-*", "browserbase-limits.json.enc"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("missing backup: %v", err)
	}
	saved, err := crypt.LoadBytes(backups[0], key, "backup/browserbase-limits")
	if err != nil || string(saved) != string(legacy) {
		t.Fatal("backup differs")
	}
	key = []byte("11234567890123456789012345678901")
	if _, err := openDailyLimits(dir, nil, key); err == nil {
		t.Fatal("wrong key accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatal("encrypted file changed")
	}
	key = nil
	if _, err := openDailyLimits(dir, nil, key); err == nil {
		t.Fatal("missing key accepted")
	}
}

func TestForgetOwnerFromEncryptedLimits(t *testing.T) {
	dir := t.TempDir()
	key := []byte("01234567890123456789012345678901")
	l, err := openDailyLimits(dir, nil, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.acquire("tg:1", 2); err != nil {
		t.Fatal(err)
	}
	if err := ForgetOwner(dir, "tg:1", key); err != nil {
		t.Fatal(err)
	}
	reloaded, err := openDailyLimits(dir, nil, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.days) != 0 {
		t.Fatal("owner counters were not erased")
	}
}
