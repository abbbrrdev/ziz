package mydata

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Prune removes expired exports and abandoned archive files left by a crash.
func (s *Store) Prune() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.pruneLocked(); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	cutoff := s.now().Add(-s.ttl)
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != 52 || !strings.HasSuffix(name, ".zip") {
			continue
		}
		token := strings.TrimSuffix(name, ".zip")
		if _, err := hex.DecodeString(token); err != nil {
			continue
		}
		if _, ok := s.rows[token]; ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
