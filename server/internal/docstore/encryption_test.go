package docstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/docgen"
)

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), nil); err == nil {
		t.Fatal("want an error without ZIZ_SECRET_KEY")
	}
}

func TestDocstoreNeverHasPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	spec := docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Лист1",
		Columns: []docgen.Column{{Name: "Секретная колонка", Type: docgen.ColText}},
		Rows:    [][]any{{"секретное содержимое строки"}},
	}}}}
	doc, _, err := s.Create("tg:1", "Секретный заголовок документа", spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "docs.json"), s.specPath(doc.ID), s.filePath(doc.ID, doc.Kind)} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Секретн") {
			t.Fatalf("plaintext leaked onto disk at %s: %s", path, b)
		}
	}
}

func TestOpenMigratesLegacyPlaintextDocsJSONAndBlobs(t *testing.T) {
	dir := t.TempDir()
	spec := docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name: "Лист1", Columns: []docgen.Column{{Name: "A", Type: docgen.ColText}}, Rows: [][]any{{"личные данные"}},
	}}}}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	doc := Doc{ID: "d1", Token: "tok1", Owner: "tg:1", Kind: docgen.Xlsx, Title: "личный документ", ExpiresAt: time.Now().Add(24 * time.Hour)}
	indexJSON, err := json.Marshal(disk{Docs: []Doc{doc}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs.json"), indexJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	blobDir := filepath.Join(dir, "docs", "d1")
	if err := os.MkdirAll(blobDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobDir, "spec.json"), specJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobDir, "file.xlsx"), []byte("личные данные как бы xlsx-байты"), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	gotDoc, gotSpec, err := s.Get("tg:1", "d1")
	if err != nil || gotDoc.Title != "личный документ" || gotSpec.Xlsx.Sheets[0].Rows[0][0] != "личные данные" {
		t.Fatalf("migrated data lost: doc=%+v spec=%+v err=%v", gotDoc, gotSpec, err)
	}

	for _, path := range []string{filepath.Join(dir, "docs.json"), filepath.Join(blobDir, "spec.json"), filepath.Join(blobDir, "file.xlsx")} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "личные данные") || strings.Contains(string(b), "личный документ") {
			t.Fatalf("plaintext still on disk after migration at %s: %s", path, b)
		}
	}
}

func TestOpenMigrationIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	doc := Doc{ID: "d1", Owner: "tg:1", Kind: docgen.Xlsx}
	indexJSON, _ := json.Marshal(disk{Docs: []Doc{doc}})
	if err := os.WriteFile(filepath.Join(dir, "docs.json"), indexJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, "docs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, testKey); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(dir, "docs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encrypted) {
		t.Fatal("re-opening an already-encrypted docs.json must not rewrite it")
	}
}

func TestOpenCorruptDocsJSONIsolatesAndStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "docs.json")
	corrupt := []byte("{not valid")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatalf("a corrupt optional-feature store must not block startup: %v", err)
	}
	if len(s.List("tg:1")) != 0 {
		t.Fatal("want an empty store after isolating the corrupt file")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("corrupt docs.json should have been renamed aside")
	}
}

func TestResolvePhotosMigratesLegacyPlaintextPendingPhoto(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	path := s.pendingPhotoPath("tg:1", "photo1")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte("личные байты фото")
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := s.ResolvePhotos("tg:1", []string{"photo1"})
	if err != nil || string(got["photo1"]) != string(legacy) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "личные") {
		t.Fatalf("plaintext still on disk after migration: %s", onDisk)
	}
}

func TestOpenRejectsUnreadableEncryptedBlob(t *testing.T) {
	for _, blob := range []string{"spec", "file"} {
		t.Run(blob, func(t *testing.T) {
			dir := t.TempDir()
			s, err := Open(dir, testKey)
			if err != nil {
				t.Fatal(err)
			}
			doc := Doc{ID: "d1", Kind: docgen.Xlsx}
			s.disk.Docs = []Doc{doc}
			if err := s.saveLocked(); err != nil {
				t.Fatal(err)
			}
			path, context := s.specPath(doc.ID), "docstore-spec"
			if blob == "file" {
				path, context = s.filePath(doc.ID, doc.Kind), "docstore-file"
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := crypt.SaveBytes(path, []byte("11234567890123456789012345678901"), context, []byte("data")); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Open(dir, testKey); err == nil {
				t.Fatal("expected unreadable blob to prevent opening")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(before) != string(after) {
				t.Fatal("encrypted blob changed")
			}
		})
	}
}
