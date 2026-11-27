package communities

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), nil, []string{"футбол"}, 3); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestCommunitiesJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey, []string{"футбол"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "секретное описание", "", true); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "communities.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретное") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextCommunitiesJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Communities: []Community{{ID: "c1", Topic: "футбол", City: "Астана", Title: "Футбол Астана", OwnerHandle: "tg:1", GroupID: "tgg:1", Public: true}}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "communities.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey, []string{"футбол"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	found := s.Find("футбол", "Астана")
	if len(found) != 1 || found[0].ID != "c1" {
		t.Fatalf("migrated data lost: %+v", found)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "communities.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "Футбол Астана") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Communities: []Community{{ID: "c1", Topic: "футбол", City: "Астана", Title: "x", OwnerHandle: "tg:1", GroupID: "tgg:1"}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "communities.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey, []string{"футбол"}, 3); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "communities.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey, []string{"футбол"}, 3); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "communities.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted communities.json must not rewrite it")
	}
}

func TestOpenCorruptCommunitiesJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "communities.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey, []string{"футбол"}, 3); err == nil {
		t.Fatal("want an error for a corrupt communities.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
