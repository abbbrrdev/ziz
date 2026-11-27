package mydata

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"
)

func TestBuildZIPNormalizesNames(t *testing.T) {
	b, err := BuildZIP(Bundle{Sections: map[string]any{"profile": map[string]string{"name": "Ada"}}, Files: []File{{Name: "../docs/a.txt", Data: []byte("hello")}}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 2 || z.File[1].Name != "docs/a.txt" {
		t.Fatalf("zip files=%v err=%v", z.File, err)
	}
}

func TestArchiveExpiryAndOwnerDelete(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	token, err := s.Put("tg:one", "my-data.zip", []byte("zip"))
	if err != nil {
		t.Fatal(err)
	}
	if name, b, err := s.Get(token); err != nil || name != "my-data.zip" || string(b) != "zip" {
		t.Fatalf("get = %q %q %v", name, b, err)
	}
	if n, err := s.DeleteOwner("tg:other"); err != nil || n != 0 {
		t.Fatalf("other delete = %d, %v", n, err)
	}
	if n, err := s.DeleteOwner("tg:one"); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if _, _, err := s.Get(token); err == nil {
		t.Fatal("deleted archive is available")
	}
}
