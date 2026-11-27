package onboarding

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
	files := []struct{ name, content, secret string }{{"onboarding.json", "{\"users\":{\"tg:secret\":{\"handle\":\"tg:secret\"}},\"invites\":{}}", "tg:secret"},
		{"waitlist.json", "{\"next\":2,\"entries\":[{\"handle\":\"wa:secret\",\"number\":1}]}", "wa:secret"}}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	key := bytes.Repeat([]byte{42}, 32)
	if _, err := Open(dir, nil); err == nil {
		t.Fatal("missing key accepted")
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	encrypted := make(map[string][]byte)
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.name))
		if err != nil {
			t.Fatal(err)
		}
		encrypted[f.name] = raw
		if bytes.Contains(raw, []byte(f.secret)) {
			t.Fatal("plaintext in encrypted file")
		}
		backup, err := crypt.LoadBytes(filepath.Join(crypt.PreEncryptBackupDir(dir, time.Now()), f.name+".enc"), key, map[string]string{"onboarding.json": "backup/onboarding-admissions", "waitlist.json": "backup/onboarding-waitlist"}[f.name])
		if err != nil || string(backup) != f.content {
			t.Fatalf("backup mismatch: %v", err)
		}
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, bytes.Repeat([]byte{43}, 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.name))
		if err != nil || !bytes.Equal(raw, encrypted[f.name]) {
			t.Fatal("encrypted file changed on reopen")
		}
	}
}
