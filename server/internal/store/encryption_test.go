package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
	if _, err := Open(t.TempDir(), make([]byte, 16)); err == nil {
		t.Fatal("want an error for a wrong-length key")
	}
}

func TestStateJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Remember("tg:1", "мой секретный диагноз"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретный") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextStateJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := state{Users: map[string]*User{
		"tg:1": {Handle: "tg:1", Facts: []string{"живёт в Астане"}},
	}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	u := st.User("tg:1", 0)
	if len(u.Facts) != 1 || u.Facts[0] != "живёт в Астане" {
		t.Fatalf("migrated data lost: %+v", u)
	}

	onDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "Астане") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
	backups, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundBackup := false
	for _, e := range backups {
		if strings.HasPrefix(e.Name(), ".pre-encrypt-") {
			t.Fatal("migration recreated a legacy backup directory")
		}
		if strings.HasPrefix(e.Name(), ".encrypted-backup-") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Fatal("want a .encrypted-backup-<date> backup directory after migration")
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := state{Users: map[string]*User{"tg:1": {Handle: "tg:1"}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	// Second start (service restart) must not fail or alter the file.
	st2, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if u := st2.User("tg:1", 0); u.Handle != "tg:1" {
		t.Fatalf("data missing after second open: %+v", u)
	}
	again, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted state.json must not rewrite it")
	}
}

func TestOpenCorruptStateJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	corrupt := []byte("{this is not valid json")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt state.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
