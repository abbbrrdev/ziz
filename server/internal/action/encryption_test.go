package action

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

func TestActionsJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateBatch("tg:1", "", "", "sig", "confirm", "Написать «Секретное Кафе»", []string{"Да", "Нет"}, []string{"да", "нет"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Секретное") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextActionsJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{
		Actions: map[string]Action{"a1": {ID: "a1", BatchID: "b1", Owner: "tg:1", Payload: "да"}},
		Batches: map[string]Batch{"b1": {ID: "b1", Owner: "tg:1", Actions: []string{"a1"}, Title: "Написать «Секретное Кафе»"}},
	}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "actions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	batch, ok := s.Batch("b1")
	if !ok || batch.Title != "Написать «Секретное Кафе»" {
		t.Fatalf("migrated data lost: %+v, ok=%v", batch, ok)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "Секретное") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Batches: map[string]Batch{"b1": {ID: "b1", Owner: "tg:1"}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "actions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted actions.json must not rewrite it")
	}
}

func TestOpenCorruptActionsJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "actions.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt actions.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
