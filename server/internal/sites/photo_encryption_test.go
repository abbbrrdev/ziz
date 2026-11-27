package sites

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPhotoEncryptionMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sites", "private", "photo_12345678.jpg")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := append([]byte{0xff, 0xd8, 0xff}, []byte("site-photo-private-marker")...)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("site-photo-private-marker")) {
		t.Fatal("plaintext photo")
	}
	got, err := s.ReadPhoto(Site{ID: "private"}, "photo_12345678")
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatalf("decrypt photo: %v", err)
	}
	wrong := bytes.Repeat([]byte{4}, 32)
	if _, err := Open(dir, wrong); err == nil {
		t.Fatal("wrong key accepted")
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatal("failed open modified photo")
	}
}
