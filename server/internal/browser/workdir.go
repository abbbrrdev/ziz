package browser

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// PrepareWorkDir recovers orphaned plaintext profiles before any browser starts.
// A profile is removed only after its encrypted replacement was saved.
func PrepareWorkDir(dataDir string, key []byte, log *slog.Logger) (string, error) {
	base, err := filepath.Abs(filepath.Join(dataDir, "browser"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	candidate, err := resolveWorkDir(base, log)
	if err != nil {
		return "", err
	}
	// Recover legacy data/browser/<owner hash> as well as the current workdir.
	dirs := []string{base, filepath.Join(base, "work"), candidate}
	if err := checkProfileConflicts(dirs); err != nil {
		return "", err
	}
	for _, dir := range dirs {
		if err := recoverProfiles(dir, base, key); err != nil {
			return "", err
		}
	}
	if err := cleanupLegacyHome(base); err != nil {
		return "", err
	}
	return candidate, nil
}

func resolveWorkDir(base string, log *slog.Logger) (string, error) {
	base, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	candidate := os.Getenv("ZIZ_BROWSER_WORKDIR")
	if candidate == "" {
		if runtime := os.Getenv("XDG_RUNTIME_DIR"); runtime != "" {
			candidate = filepath.Join(runtime, "ziz", "browser")
		} else {
			candidate = "/run/ziz/browser"
		}
	}
	err = privateWorkDir(candidate)
	if err == nil {
		err = requireTmpfs(candidate)
	}
	if err != nil {
		if log == nil {
			log = slog.Default()
		}
		log.Warn("browser work directory unavailable; falling back to data directory (profiles may persist on disk)", "err", err)
		candidate = filepath.Join(base, "work")
		if err := privateWorkDir(candidate); err != nil {
			return "", fmt.Errorf("browser: fallback work directory: %w", err)
		}
	}
	return candidate, nil
}

func privateWorkDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("browser: work directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("browser: work directory is not a directory")
	}
	if info.Mode().Perm() != 0700 {
		return errors.New("browser: work directory permissions must be 0700")
	}
	return nil
}

func recoverProfiles(dir, base string, key []byte) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != 64 || !entry.IsDir() {
			continue
		}
		if _, err := hex.DecodeString(name); err != nil {
			continue
		}
		if len(key) != 32 {
			return errors.New("browser: 32-byte key required to recover working profile")
		}
		unlock, err := lockProfile(base, name)
		if errors.Is(err, errProfileLocked) {
			continue
		}
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if filepath.Clean(dir) == filepath.Clean(base) {
			inUse, err := chromeUsesLegacyProfile(path)
			if err != nil {
				unlock()
				return fmt.Errorf("browser: cannot verify legacy profile is unused: %w", err)
			}
			if inUse {
				unlock()
				return errors.New("browser: legacy profile is used by Chromium; stop the old process before startup")
			}
		}
		if err := saveEncryptedProfile(path, filepath.Join(base, name+".profile.enc"), key); err != nil {
			unlock()
			return fmt.Errorf("browser: recover working profile (retained): %w", err)
		}
		if err := os.RemoveAll(path); err != nil {
			unlock()
			return fmt.Errorf("browser: remove recovered profile: %w", err)
		}
		unlock()
	}
	return nil
}

// Refuse ambiguous recovery before writing anything, preserving both sources.
func checkProfileConflicts(dirs []string) error {
	seenDirs := map[string]bool{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		dir = filepath.Clean(dir)
		if seenDirs[dir] {
			continue
		}
		seenDirs[dir] = true
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || len(name) != 64 {
				continue
			}
			if _, err := hex.DecodeString(name); err != nil {
				continue
			}
			if seen[name] {
				return errors.New("browser: conflicting working profiles; recovery requires manual intervention")
			}
			seen[name] = true
		}
	}
	return nil
}
