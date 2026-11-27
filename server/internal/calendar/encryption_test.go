package calendar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenStoreRequiresKey(t *testing.T) {
	if _, err := OpenStore(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestCalendarJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := st.Create("tg:1", Event{Title: "секретный визит к врачу", Start: now, End: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "calendar.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретный") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenStoreMigratesLegacyPlaintextAndKeepsICSToken(t *testing.T) {
	dir := t.TempDir()
	legacy := map[string]*handleCal{
		"tg:1": {ICSToken: "abc123", Events: []Event{{ID: "e1", Title: "врач", Start: time.Now(), End: time.Now().Add(time.Hour)}}},
	}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calendar.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := OpenStore(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	handle, ok := st.HandleForToken("abc123")
	if !ok || handle != "tg:1" {
		t.Fatalf("ICS token lost in migration: handle=%q ok=%v", handle, ok)
	}
	events := st.List("tg:1", time.Now().Add(-time.Hour), time.Now().Add(2*time.Hour))
	if len(events) != 1 || events[0].Title != "врач" {
		t.Fatalf("event lost in migration: %+v", events)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "calendar.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "abc123") || strings.Contains(string(onDisk), "врач") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenStoreMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := map[string]*handleCal{"tg:1": {ICSToken: "tok"}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "calendar.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "calendar.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "calendar.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted calendar.json must not rewrite it")
	}
}

func TestOpenStoreCorruptFileErrorsWithoutLosingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calendar.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir, testKey); err == nil {
		t.Fatal("want an error for a corrupt calendar.json")
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v %q", err, onDisk)
	}
}
