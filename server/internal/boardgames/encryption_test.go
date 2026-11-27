package boardgames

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

func TestBoardgamesJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("tg:1", "без алкоголя, личный секретный повод", []Option{{Label: "Пятница", DateISO: "2026-12-04"}}, almaty, time.Now()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "boardgames.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретный") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextBoardgamesJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Meetups: []Meetup{{ID: "m1", Owner: "tg:1", Notes: "личная причина", Options: []Option{{ID: "o1", Label: "Пятница", DateISO: "2026-12-04"}}}}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "boardgames.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("tg:1", "m1")
	if err != nil || got.Notes != "личная причина" {
		t.Fatalf("migrated data lost: %+v, %v", got, err)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "boardgames.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "причина") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{Meetups: []Meetup{{ID: "m1", Owner: "tg:1"}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "boardgames.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "boardgames.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "boardgames.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted boardgames.json must not rewrite it")
	}
}

func TestOpenCorruptBoardgamesJSONErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "boardgames.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt boardgames.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
