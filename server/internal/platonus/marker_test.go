package platonus

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialAndMetadataEncryptedOnDisk(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	marker := "ZIZ_PRIVATE_MARKER_PLATONUS"
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	s.rows = []Credential{{Owner: marker, Email: marker, Password: marker}}
	if err := s.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "platonus.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(marker)) {
		t.Fatal("plaintext marker")
	}
	reopened, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.rows[0]
	if got.Owner != marker || got.Email != marker || got.Password != marker {
		t.Fatal("credential did not round trip")
	}
}
