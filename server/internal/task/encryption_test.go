package task

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestTasksJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("tg:1", "найти секретный диагноз врача", nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "диагноз") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextTasksJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := []*Task{{ID: "t1", Owner: "tg:1", Goal: "узнать результат анализа", Status: StatusActive}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("t1")
	if err != nil || got.Goal != "узнать результат анализа" {
		t.Fatalf("migrated data lost: %+v, %v", got, err)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "анализа") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := []*Task{{ID: "t1", Owner: "tg:1", Goal: "x", Status: StatusActive}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted tasks.json must not rewrite it")
	}
}

func TestOpenCorruptTasksJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt tasks.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
