package mobileapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenSkillsStoreRequiresKey(t *testing.T) {
	if _, err := OpenSkillsStore(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestOpenSkillsStoreMigratesLegacyPlaintext(t *testing.T) {
	dir := t.TempDir()
	legacy := skillsDisk{Overrides: map[string]map[string]bool{"tg:627500744": {"gov": true}}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "mobile"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mobile", "skills.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := OpenSkillsStore(dir, testKey())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Enabled("tg:627500744", SkillDef{ID: "gov", GloballyEnabled: true}); !got {
		t.Fatal("migrated override lost")
	}
	onDisk, err := readAllFilesContaining(filepath.Join(dir, "mobile"))
	if err != nil {
		t.Fatal(err)
	}
	if contains(onDisk, "627500744") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenSkillsStoreMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := skillsDisk{Overrides: map[string]map[string]bool{"tg:1": {"gov": true}}}
	b, _ := json.Marshal(legacy)
	if err := os.MkdirAll(filepath.Join(dir, "mobile"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mobile", "skills.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSkillsStore(dir, testKey()); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSkillsStore(dir, testKey()); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted skills.json must not rewrite it")
	}
}

func TestOpenSkillsStoreCorruptFileErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "mobile"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mobile", "skills.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSkillsStore(dir, testKey()); err == nil {
		t.Fatal("want an error for a corrupt skills.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
