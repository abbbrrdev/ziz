// Package calllog stores encrypted call transcripts and optional audio for seven days.
package calllog

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const Retention = 7 * 24 * time.Hour
const MaxAudioBytes = 8 << 20
const cipherContext = "calllog"

// Entry holds a transcript and optional WAV recording.
type Entry struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	AudioWAV  []byte    `json:"audio_wav,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct {
	mu       sync.Mutex
	dir      string
	key      []byte
	now      func() time.Time
	versions map[string]uint64
}

// Ticket identifies an owner's active call session within a particular Store.
type Ticket struct {
	store   *Store
	owner   string
	version uint64
}

// ErrStaleTicket means the owner deleted their data after the call began.
var ErrStaleTicket = errors.New("calllog: call session invalidated")

// Open creates a store rooted under dataDir and removes expired entries.
func Open(dataDir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "calllog"); err != nil {
		return nil, err
	}
	s := &Store{dir: filepath.Join(dataDir, "calllog"), key: append([]byte(nil), key...), now: time.Now, versions: make(map[string]uint64)}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return nil, err
	}
	if err := s.Cleanup(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path(owner string) string {
	h := sha256.Sum256([]byte(owner))
	return filepath.Join(s.dir, hex.EncodeToString(h[:])+".json.enc")
}
func (s *Store) load(path string) ([]Entry, error) {
	var entries []Entry
	err := crypt.LoadJSON(path, s.key, cipherContext, &entries)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}
func (s *Store) save(path string, entries []Entry) error {
	if len(entries) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return crypt.SaveJSON(path, s.key, cipherContext, entries)
}
func alive(entries []Entry, now time.Time) []Entry {
	result := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if now.Before(e.CreatedAt.Add(Retention)) {
			result = append(result, e)
		}
	}
	return result
}
func validateOwner(owner string) error {
	if strings.TrimSpace(owner) == "" {
		return errors.New("calllog: owner is required")
	}
	return nil
}

// Begin creates a ticket for a call. DeleteOwner invalidates all prior tickets.
func (s *Store) Begin(owner string) (Ticket, error) {
	if err := validateOwner(owner); err != nil {
		return Ticket{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Ticket{store: s, owner: owner, version: s.versions[owner]}, nil
}

// AddCurrent saves only if the ticket has not been invalidated by DeleteOwner.
func (s *Store) AddCurrent(ticket Ticket, entry Entry) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ticket.store != s || ticket.owner == "" || ticket.version != s.versions[ticket.owner] {
		return Entry{}, ErrStaleTicket
	}
	return s.addLocked(ticket.owner, entry)
}

func (s *Store) addLocked(owner string, entry Entry) (Entry, error) {
	if strings.TrimSpace(entry.Text) == "" {
		return Entry{}, errors.New("calllog: transcript is empty")
	}
	if len(entry.AudioWAV) > MaxAudioBytes {
		return Entry{}, errors.New("calllog: audio exceeds 8 MiB")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Entry{}, err
	}
	entry.ID = hex.EncodeToString(id[:])
	entry.CreatedAt = s.now().UTC()
	path := s.path(owner)
	entries, err := s.load(path)
	if err != nil {
		return Entry{}, err
	}
	entries = append(alive(entries, s.now()), entry)
	if err := s.save(path, entries); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// List returns only the owner's unexpired transcripts.
func (s *Store) List(owner string) ([]Entry, error) {
	if err := validateOwner(owner); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.path(owner)
	entries, err := s.load(path)
	if err != nil {
		return nil, err
	}
	current := alive(entries, s.now())
	if len(current) != len(entries) {
		if err := s.save(path, current); err != nil {
			return nil, err
		}
	}
	return current, nil
}

// Delete deletes an entry only within the given owner's transcripts.
func (s *Store) Delete(owner, id string) error {
	if err := validateOwner(owner); err != nil {
		return err
	}
	if id == "" {
		return errors.New("calllog: id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.path(owner)
	entries, err := s.load(path)
	if err != nil {
		return err
	}
	current := alive(entries, s.now())
	kept := make([]Entry, 0, len(current))
	for _, e := range current {
		if e.ID != id {
			kept = append(kept, e)
		}
	}
	if len(kept) == len(entries) {
		return nil
	}
	return s.save(path, kept)
}

// Cleanup removes expired transcripts from all owner files.
func (s *Store) Cleanup() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".json.enc") {
			continue
		}
		path := filepath.Join(s.dir, f.Name())
		entries, err := s.load(path)
		if err != nil {
			return fmt.Errorf("calllog cleanup: %w", err)
		}
		current := alive(entries, s.now())
		if len(current) != len(entries) {
			if err := s.save(path, current); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteOwner deletes all transcripts belonging to owner.
func (s *Store) DeleteOwner(owner string) error {
	if err := validateOwner(owner); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.versions[owner]++
	err := os.Remove(s.path(owner))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
