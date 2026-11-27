package browser

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverProfilesSavesBeforeRemovingAndSkipsLocked(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "browser")
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{7}, 32)
	hash := sha256.Sum256([]byte("owner"))
	name := hex.EncodeToString(hash[:])
	profile := filepath.Join(work, name)
	if err := os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "cookie"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockProfile(base, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoverProfiles(work, base, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatal("locked profile removed", err)
	}
	unlock()
	if err := recoverProfiles(work, base, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("profile not removed", err)
	}
	restored := filepath.Join(root, "restored")
	if err := restoreProfile(restored, filepath.Join(base, name+".profile.enc"), key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(restored, "cookie"))
	if err != nil || string(b) != "secret" {
		t.Fatalf("restored: %q %v", b, err)
	}
}

func TestRecoverProfilesRetainsOnSaveFailure(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	base := filepath.Join(root, "base")
	name := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	profile := filepath.Join(work, name)
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, name+".profile.enc"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := recoverProfiles(work, base, bytes.Repeat([]byte{1}, 32)); err == nil {
		t.Fatal("expected save error")
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatal("profile removed after failure", err)
	}
}

func TestCleanupLegacyHomeRespectsActiveProcess(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	old := legacyHomeInUse
	defer func() { legacyHomeInUse = old }()
	legacyHomeInUse = func(string) (bool, error) { return true, nil }
	if err := cleanupLegacyHome(base); err == nil {
		t.Fatal("expected active process error")
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal(err)
	}
	legacyHomeInUse = func(string) (bool, error) { return false, nil }
	if err := cleanupLegacyHome(base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("legacy home not removed")
	}
}

func TestResolveWorkDirRelativeDataFallback(t *testing.T) {
	t.Setenv("ZIZ_BROWSER_WORKDIR", "invalid-relative")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	base, err := filepath.Rel(cwd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, err := resolveWorkDir(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("workdir not absolute: %s", dir)
	}
}

func TestConflictingProfilesArePreserved(t *testing.T) {
	root := t.TempDir()
	one := filepath.Join(root, "one")
	two := filepath.Join(root, "two")
	name := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, dir := range []string{one, two} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkProfileConflicts([]string{one, two}); err == nil {
		t.Fatal("expected conflict")
	}
	for _, dir := range []string{one, two} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
