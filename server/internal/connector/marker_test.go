package connector

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestConnectorAndMetadataEncryptedOnDisk(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	marker := "ZIZ_PRIVATE_MARKER_CONNECTOR"
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	s.rows = []Connector{{Owner: marker, Name: marker, Token: marker, RefreshToken: marker}}
	if err := s.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "connectors.json"))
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
	if got.Owner != marker || got.Name != marker || got.Token != marker || got.RefreshToken != marker {
		t.Fatal("connector did not round trip")
	}
}
