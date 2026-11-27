// Package grouphistory keeps explicitly enabled group-chat text for a short,
// encrypted retention window. It is deliberately separate from group.Store:
// polls and operational counters must never turn into a chat transcript.
package grouphistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// Entry is one text message retained solely for a catch-up summary.
type Entry struct {
	At         time.Time `json:"at"`
	AuthorID   string    `json:"author_id"`
	AuthorName string    `json:"author_name"`
	Text       string    `json:"text"`
}

type index struct {
	Enabled map[string]bool `json:"enabled"`
}

// Store writes one opaque encrypted file per group below data/group_history.
// Group handles are hashed for filenames so neither filenames nor contents
// reveal who participated in a chat.
type Store struct {
	mu      sync.Mutex
	dir     string
	key     []byte
	hours   time.Duration
	now     func() time.Time
	enabled map[string]bool
	loaded  map[string][]Entry
}

// Open creates (or opens) the opt-in history directory. Callers must only
// create it when the feature flag is on; an encryption key is never optional.
func Open(dataDir string, key []byte, hours int) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("group history needs ZIZ_SECRET_KEY")
	}
	if hours < 1 || hours > 48 {
		return nil, errors.New("group history retention must be from 1 to 48 hours")
	}
	dir := filepath.Join(dataDir, "group_history")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, key: slices.Clone(key), hours: time.Duration(hours) * time.Hour, now: time.Now, enabled: map[string]bool{}, loaded: map[string][]Entry{}}
	if err := s.loadIndex(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetNow is for deterministic tests.
func (s *Store) SetNow(now func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now != nil {
		s.now = now
	}
}

func (s *Store) indexPath() string { return filepath.Join(s.dir, "index.enc") }

func (s *Store) historyPath(groupID string) string {
	hash := sha256.Sum256([]byte(groupID))
	return filepath.Join(s.dir, hex.EncodeToString(hash[:])+".enc")
}

func (s *Store) loadIndex() error {
	b, err := os.ReadFile(s.indexPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved index
	if err := s.decryptJSON(b, &saved); err != nil {
		return fmt.Errorf("decrypt group history index: %w", err)
	}
	if saved.Enabled != nil {
		s.enabled = saved.Enabled
	}
	return nil
}

func (s *Store) saveIndexLocked() error {
	return s.encryptJSON(s.indexPath(), index{Enabled: s.enabled})
}

// Enable starts recording a group. It reports whether this call changed its
// state, which lets the caller avoid repeating the privacy notice.
func (s *Store) Enable(groupID string) (bool, error) {
	if strings.TrimSpace(groupID) == "" {
		return false, errors.New("group id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enabled[groupID] {
		return false, nil
	}
	s.enabled[groupID] = true
	if err := s.saveIndexLocked(); err != nil {
		delete(s.enabled, groupID)
		return false, err
	}
	return true, nil
}

// Disable irreversibly deletes this group's ciphertext immediately.
func (s *Store) Disable(groupID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled[groupID] {
		return false, nil
	}
	delete(s.enabled, groupID)
	delete(s.loaded, groupID)
	if err := os.Remove(s.historyPath(groupID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := s.saveIndexLocked(); err != nil {
		// A missing index is fail-closed on the next startup; retaining a stale
		// enabled bit would be worse than requiring the group to opt in again.
		_ = os.Remove(s.indexPath())
		return false, err
	}
	return true, nil
}

func (s *Store) Enabled(groupID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled[groupID]
}

// Append records a text message only when consent is currently active.
func (s *Store) Append(groupID string, entry Entry) (bool, error) {
	entry.Text = strings.TrimSpace(entry.Text)
	if entry.Text == "" || strings.TrimSpace(entry.AuthorID) == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled[groupID] {
		return false, nil
	}
	entries, err := s.entriesLocked(groupID)
	if err != nil {
		return false, err
	}
	now := s.now()
	if entry.At.IsZero() || entry.At.After(now) {
		entry.At = now
	}
	entries = append(entries, entry)
	entries = s.prune(entries)
	s.loaded[groupID] = entries
	if err := s.saveEntriesLocked(groupID, entries); err != nil {
		return false, err
	}
	return true, nil
}

// Messages returns retained entries since the requested time. enabled is
// false (with no error) when that group never opted in or was forgotten.
func (s *Store) Messages(groupID string, since time.Time) (entries []Entry, enabled bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled[groupID] {
		return nil, false, nil
	}
	all, err := s.entriesLocked(groupID)
	if err != nil {
		return nil, true, err
	}
	kept := s.prune(all)
	if len(kept) != len(all) {
		s.loaded[groupID] = kept
		if err := s.saveEntriesLocked(groupID, kept); err != nil {
			return nil, true, err
		}
	}
	for _, entry := range kept {
		if !entry.At.Before(since) {
			entries = append(entries, entry)
		}
	}
	return slices.Clone(entries), true, nil
}

// HasAuthor makes private catch-up conservative: someone can request a
// group's history only after Ziz has observed that person in that group.
func (s *Store) HasAuthor(groupID, authorID string) (enabled, found bool, err error) {
	entries, enabled, err := s.Messages(groupID, time.Time{})
	if err != nil || !enabled {
		return enabled, false, err
	}
	for _, entry := range entries {
		if entry.AuthorID == authorID {
			return true, true, nil
		}
	}
	return true, false, nil
}

// GroupsForAuthor returns only groups where this person has appeared during
// the retention window. It supports a private catch-up when there is exactly
// one unambiguous recorded group, without listing unrelated chat histories.
func (s *Store) GroupsForAuthor(authorID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var groups []string
	for groupID := range s.enabled {
		entries, err := s.entriesLocked(groupID)
		if err != nil {
			return nil, err
		}
		kept := s.prune(entries)
		if len(kept) != len(entries) {
			s.loaded[groupID] = kept
			if err := s.saveEntriesLocked(groupID, kept); err != nil {
				return nil, err
			}
		}
		for _, entry := range kept {
			if entry.AuthorID == authorID {
				groups = append(groups, groupID)
				break
			}
		}
	}
	return groups, nil
}

// Purge removes expired entries from every opted-in group. It is safe to run
// frequently in the background and never logs or returns message text.
func (s *Store) Purge() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for groupID := range s.enabled {
		entries, err := s.entriesLocked(groupID)
		if err != nil {
			return err
		}
		kept := s.prune(entries)
		if len(kept) == len(entries) {
			continue
		}
		s.loaded[groupID] = kept
		if err := s.saveEntriesLocked(groupID, kept); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) entriesLocked(groupID string) ([]Entry, error) {
	if entries, ok := s.loaded[groupID]; ok {
		return entries, nil
	}
	b, err := os.ReadFile(s.historyPath(groupID))
	if errors.Is(err, os.ErrNotExist) {
		s.loaded[groupID] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := s.decryptJSON(b, &entries); err != nil {
		return nil, fmt.Errorf("decrypt group history: %w", err)
	}
	s.loaded[groupID] = entries
	return entries, nil
}

func (s *Store) prune(entries []Entry) []Entry {
	cutoff := s.now().Add(-s.hours)
	return slices.DeleteFunc(entries, func(entry Entry) bool { return entry.At.Before(cutoff) })
}

func (s *Store) saveEntriesLocked(groupID string, entries []Entry) error {
	return s.encryptJSON(s.historyPath(groupID), entries)
}

func (s *Store) encryptJSON(path string, value any) error {
	plain, err := json.Marshal(value)
	if err != nil {
		return err
	}
	encoded, err := crypt.EncryptContext(s.key, "group-history", plain)
	if err != nil {
		return err
	}
	return writeAtomic(path, []byte(encoded))
}

func (s *Store) decryptJSON(encoded []byte, value any) error {
	plain, err := crypt.DecryptContext(s.key, "group-history", string(encoded))
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, value)
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
