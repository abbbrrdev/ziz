package google

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTokenAndMetadataEncryptedOnDisk(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	marker := "ZIZ_PRIVATE_MARKER_GOOGLE"
	s, err := Open(dir, Config{}, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.tokens[marker] = Token{AccessToken: marker, RefreshToken: marker, Email: marker}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "google.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(marker)) {
		t.Fatal("plaintext marker")
	}
	reopened, err := Open(dir, Config{}, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.tokens[marker]
	if got.AccessToken != marker || got.RefreshToken != marker || got.Email != marker {
		t.Fatal("token did not round trip")
	}
}
