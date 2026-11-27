package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rauan/ziz/internal/crypt"
)

const memoryFileVersion = 2

type legacyDiskState struct {
	Version int                   `json:"version"`
	Users   map[string]userMemory `json:"users"`
}

type encryptedState struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}

func memoryDir(dataDir string) string        { return filepath.Join(dataDir, "memory") }
func legacyMemoryPath(dataDir string) string { return filepath.Join(dataDir, "memory.json") }

func (s *Store) open() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := s.migrateLegacyLocked(); err != nil {
		return err
	}
	paths, err := s.userPathsLocked()
	if err != nil {
		return err
	}
	for _, path := range paths {
		u, found, dirty, err := s.loadUserLocked(path)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if s.pruneUser(&u, s.now()) || dirty {
			if err := s.saveUserLocked(path, u); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) pathFor(handle string) string {
	sum := sha256.Sum256([]byte(handle))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:])+".json.enc")
}

func (s *Store) userPathsLocked() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json.enc") {
			paths = append(paths, filepath.Join(s.dir, entry.Name()))
		}
	}
	return paths, nil
}

func (s *Store) loadUserLocked(path string) (userMemory, bool, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return userMemory{}, false, false, nil
	}
	if err != nil {
		return userMemory{}, false, false, err
	}
	var wrapped encryptedState
	if err := jsonUnmarshal(b, &wrapped); err != nil {
		return userMemory{}, false, false, fmt.Errorf("parse encrypted memory: %w", err)
	}
	if wrapped.Version != memoryFileVersion || wrapped.Ciphertext == "" {
		return userMemory{}, false, false, errors.New("memory file is not an encrypted per-user memory file")
	}
	plain, err := crypt.DecryptContext(s.key, "memory", wrapped.Ciphertext)
	if err != nil {
		return userMemory{}, false, false, fmt.Errorf("decrypt memory: %w", err)
	}
	var u userMemory
	if err := jsonUnmarshal(plain, &u); err != nil {
		return userMemory{}, false, false, fmt.Errorf("parse memory: %w", err)
	}
	if u.Version != memoryFileVersion {
		return userMemory{}, false, false, fmt.Errorf("unsupported memory version %d", u.Version)
	}
	dirty := false
	for _, entry := range u.Entries {
		dirty = dirty || entry.legacyVector
	}
	return u, true, dirty, nil
}

func (s *Store) saveUserLocked(path string, u userMemory) error {
	u.Version = memoryFileVersion
	plain, err := jsonMarshal(u)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.EncryptContext(s.key, "memory", plain)
	if err != nil {
		return fmt.Errorf("encrypt memory: %w", err)
	}
	b, err := jsonMarshal(encryptedState{Version: memoryFileVersion, Ciphertext: ciphertext})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) removeUserLocked(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) migrateLegacyLocked() error {
	b, err := os.ReadFile(s.legacyPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var wrapped encryptedState
	if err := jsonUnmarshal(b, &wrapped); err != nil {
		return fmt.Errorf("parse encrypted memory.json: %w", err)
	}
	if wrapped.Version != 1 || wrapped.Ciphertext == "" {
		return errors.New("memory.json is not an encrypted memory file; move it away before enabling memory")
	}
	plain, err := crypt.DecryptContext(s.key, "memory", wrapped.Ciphertext)
	if err != nil {
		return fmt.Errorf("decrypt memory.json: %w", err)
	}
	var old legacyDiskState
	if err := jsonUnmarshal(plain, &old); err != nil {
		return fmt.Errorf("parse memory.json: %w", err)
	}
	if old.Version != 1 {
		return fmt.Errorf("unsupported memory.json version %d", old.Version)
	}
	for handle, u := range old.Users {
		u.Version = memoryFileVersion
		if err := s.saveUserLocked(s.pathFor(handle), u); err != nil {
			return err
		}
	}
	// The new files have all been atomically written. Remove the shared source
	// so its large JSON vectors no longer consume disk or get rewritten.
	return os.Remove(s.legacyPath)
}

func (s *Store) backfillPath(ctx context.Context, path string) error {
	s.mu.Lock()
	u, found, dirty, err := s.loadUserLocked(path)
	if err != nil || !found {
		s.mu.Unlock()
		return err
	}
	if dirty {
		if err := s.saveUserLocked(path, u); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	var pending []Entry
	for _, entry := range u.Entries {
		if len(entry.Vector) == 0 {
			pending = append(pending, entry)
		}
	}
	s.mu.Unlock()
	if len(pending) == 0 || s.embedder == nil {
		return nil
	}
	texts := make([]string, len(pending))
	for i := range pending {
		texts[i] = pending[i].Text
	}
	vectors, err := s.embed(ctx, texts)
	if err != nil {
		return err
	}
	if len(vectors) != len(pending) {
		return errors.New("memory embedding count does not match pending chunks")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, dirty, err = s.loadUserLocked(path)
	if err != nil || !found {
		return err
	}
	changed := dirty
	for i, pendingEntry := range pending {
		for n := range u.Entries {
			if u.Entries[n].ID == pendingEntry.ID && len(u.Entries[n].Vector) == 0 {
				u.Entries[n].Vector = vectors[i]
				changed = true
				break
			}
		}
	}
	if changed {
		return s.saveUserLocked(path, u)
	}
	return nil
}
