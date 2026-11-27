package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileV2MarkerAndWrongKey(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	file := filepath.Join(root, "profile.enc")
	dest := filepath.Join(root, "restored")
	marker := []byte("ZIZ_PRIVATE_MARKER_BROWSER")
	key := bytes.Repeat([]byte{7}, 32)
	wrong := bytes.Repeat([]byte{8}, 32)
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Cookies"), marker, 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveEncryptedProfile(src, file, key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, marker) || !bytes.HasPrefix(b, []byte("ziz2:")) {
		t.Fatal("profile is not v2 ciphertext")
	}
	if err := restoreProfile(dest, file, wrong); err == nil {
		t.Fatal("wrong key accepted")
	}
	if err := restoreProfile(dest, file, key); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(filepath.Join(dest, "Cookies"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, marker) {
		t.Fatal("profile did not round trip")
	}
}
