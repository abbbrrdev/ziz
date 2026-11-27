package browser

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

func TestForgetProfileRemovesOnlyOwnerProfile(t *testing.T) {
	data := t.TempDir()
	for _, owner := range []string{"tg:one", "tg:two"} {
		hash := sha256.Sum256([]byte(owner))
		name := hex.EncodeToString(hash[:])
		if err := os.MkdirAll(filepath.Join(data, "browser", name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(data, "browser", name+".profile.enc"), []byte(owner), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ForgetProfile(data, "tg:one"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		owner string
		want  bool
	}{{"tg:one", false}, {"tg:two", true}} {
		hash := sha256.Sum256([]byte(tc.owner))
		_, err := os.Stat(filepath.Join(data, "browser", hex.EncodeToString(hash[:])+".profile.enc"))
		if (err == nil) != tc.want {
			t.Fatalf("profile for %s exists=%t, want %t", tc.owner, err == nil, tc.want)
		}
	}
}

func TestCloseRetainsWorkingProfileOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile")
	if err := os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(profile, "state")
	contents := []byte("session state")
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	s := &Session{profileDir: profile, profileFile: dir, profileKey: make([]byte, 32)}
	if err := s.Close(); err == nil {
		t.Fatal("expected save error")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, contents) {
		t.Fatalf("working profile was not preserved: %v", err)
	}
}
