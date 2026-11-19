package photoedit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// ---- daily limit — same shape as internal/sticker's data/stickers.json ----

type ownerState struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type disk struct {
	Owners map[string]ownerState `json:"owners"`
}

// Store persists data/photo_edit.json atomically — ZIZ_PHOTO_EDIT_PER_DAY's
// per-owner-per-day counter.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "photo_edit.json"), disk: disk{Owners: map[string]ownerState{}}}
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, err
	}
	if s.disk.Owners == nil {
		s.disk.Owners = map[string]ownerState{}
	}
	return s, nil
}

// Allow reports whether owner may edit one more photo on date (YYYY-MM-DD)
// without exceeding limit. It does not consume the quota — call Mark after
// the edit actually runs.
func (s *Store) Allow(owner, date string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.disk.Owners[owner]
	return state.Date != date || state.Count < limit
}

// Mark records one more edit by owner on date.
func (s *Store) Mark(owner, date string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.Owners == nil {
		s.disk.Owners = map[string]ownerState{}
	}
	state := s.disk.Owners[owner]
	if state.Date != date {
		state.Date, state.Count = date, 0
	}
	state.Count++
	s.disk.Owners[owner] = state
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.disk, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
