package sites

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/sites/templates"
)

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestSitesJSONNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	site, err := s.Create("tg:1", templates.SiteContent{Kind: templates.Wedding, Title: "секретное торжество"})
	if err != nil {
		t.Fatal(err)
	}
	_ = site
	b, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретное") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestOpenMigratesLegacyPlaintextSitesJSON(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{RSVPs: map[string][]RSVP{}, Sites: []Site{{ID: "s1", Owner: "tg:1", Slug: "abc123", Content: templates.SiteContent{Kind: templates.Wedding, Title: "личный секрет"}, Published: true}}}
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sites.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if s.corrupt {
		t.Fatal("legacy plaintext must migrate cleanly, not be treated as corrupt")
	}
	got, err := s.Get("tg:1", "abc123")
	if err != nil || got.Content.Title != "личный секрет" {
		t.Fatalf("migrated data lost: %+v, %v", got, err)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "секрет") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	legacy := disk{RSVPs: map[string][]RSVP{}, Sites: []Site{{ID: "s1", Owner: "tg:1", Slug: "abc123", Content: templates.SiteContent{Kind: templates.Wedding, Title: "x"}}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "sites.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if s2.corrupt {
		t.Fatal("re-opening an already-encrypted sites.json must not look corrupt")
	}
	again, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted sites.json must not rewrite it")
	}
}
