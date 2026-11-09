package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBrowserProfileEncryptedOnDisk(t *testing.T) {
	key := bytes.Repeat([]byte{9}, 32)
	dir := filepath.Join(t.TempDir(), "profile")
	file := filepath.Join(t.TempDir(), "owner.profile.enc")
	cookie := []byte("sensitive-session-cookie")
	if err := os.MkdirAll(filepath.Join(dir, "Default"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Default", "Cookies"), cookie, 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveEncryptedProfile(dir, file, key); err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, cookie) {
		t.Fatal("cookie is plaintext in encrypted profile")
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err = restoreProfile(dir, file, key); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(filepath.Join(dir, "Default", "Cookies"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, cookie) {
		t.Fatalf("cookie restored as %q", restored)
	}
}
