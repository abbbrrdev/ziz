package pending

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
}

func TestPendingActionsJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"phone":"+77011234567","message":"секретное сообщение"}`)
	if _, _, err := s.Create("tg:1", "contact_business", "", args, "Написать «Кафе»"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pending_actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретное") || strings.Contains(string(b), "77011234567") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextPendingActionsJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Actions: map[string]Action{
		"a1": {ID: "a1", Owner: "tg:1", Kind: "contact_business", Args: json.RawMessage(`{"phone":"+77011234567"}`), Summary: "Написать «Кафе»"},
	}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pending_actions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get("a1")
	if !ok || got.Owner != "tg:1" || got.Summary != "Написать «Кафе»" {
		t.Fatalf("migrated data lost: %+v, ok=%v", got, ok)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "pending_actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "77011234567") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Actions: map[string]Action{"a1": {ID: "a1", Owner: "tg:1"}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "pending_actions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "pending_actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "pending_actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted pending_actions.json must not rewrite it")
	}
}

func TestOpenCorruptPendingActionsJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pending_actions.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt pending_actions.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
