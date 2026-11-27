// Package boardgames holds the minimal durable record behind задача 50
// ("собрать друзей на настолки"): one gathering being organized, its
// candidate evenings, and where its votes live — a native group poll
// (internal/group), a link page (internal/sites, Kind "meetup"), or both.
// It intentionally does not import either: both routes it only pass back
// already-fetched vote data for Merge (merge.go) to combine into one
// summary, keeping this package a plain, independently testable leaf.
package boardgames

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/crypt"
)

var (
	ErrNotFound = errors.New("meetup not found")
	ErrOwner    = errors.New("meetup belongs to another person")
)

// Option is one evening the organizer offered. ID is stable across edits;
// DateISO/Time are used only to compute Meetup.ExpiresAt — the guest-facing
// page shows Label as-is (free text, like a mini-site's other dictated
// fields — see docs/architecture/sites.md).
type Option struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	DateISO string `json:"date_iso"`
	Time    string `json:"time,omitempty"`
}

// Meetup is one gathering being organized. Owner is the organizer's stable
// chat handle, never a display name.
type Meetup struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`
	Options   []Option  `json:"options"`
	Notes     string    `json:"notes,omitempty"` // important conditions, shown to guests as-is
	GroupID   string    `json:"group_id,omitempty"`
	PollID    string    `json:"poll_id,omitempty"`
	SiteSlug  string    `json:"site_slug,omitempty"`
	ChosenID  string    `json:"chosen_option_id,omitempty"`
	Closed    bool      `json:"closed,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Chosen returns the picked Option and true once the organizer has decided.
func (m Meetup) Chosen() (Option, bool) {
	if m.ChosenID == "" {
		return Option{}, false
	}
	for _, o := range m.Options {
		if o.ID == m.ChosenID {
			return o, true
		}
	}
	return Option{}, false
}

type disk struct {
	Meetups []Meetup `json:"meetups"`
}

// Store writes data/boardgames.json encrypted — notes and options are
// personal (docs/security-audit-2026-11.md №12).
type Store struct {
	mu   sync.Mutex
	path string
	dir  string
	key  []byte
	disk disk
	now  func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "boardgames.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "boardgames.json"), dir: dir, key: append([]byte(nil), key...), now: time.Now}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "boardgames", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("boardgames.json: %w", err)
	}
	return s, nil
}

// Create validates 1–8 evening options (each a non-empty label and a valid
// YYYY-MM-DD date, HH:MM time optional) and sets ExpiresAt to the latest
// option's date, end of day in loc, plus 24h — задача 50's "до даты встречи
// + сутки".
func (s *Store) Create(owner, notes string, options []Option, loc *time.Location, now time.Time) (Meetup, error) {
	if owner == "" {
		return Meetup{}, errors.New("meetup owner is required")
	}
	if len(options) == 0 || len(options) > 8 {
		return Meetup{}, errors.New("нужно от 1 до 8 вариантов вечера")
	}
	clean := make([]Option, 0, len(options))
	var latest time.Time
	for _, o := range options {
		label := strings.TrimSpace(o.Label)
		if label == "" {
			return Meetup{}, errors.New("у варианта вечера должно быть название")
		}
		d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(o.DateISO), loc)
		if err != nil {
			return Meetup{}, fmt.Errorf("дата варианта %q должна быть в формате YYYY-MM-DD: %w", label, err)
		}
		t := strings.TrimSpace(o.Time)
		if t != "" {
			if _, err := time.ParseInLocation("15:04", t, loc); err != nil {
				return Meetup{}, fmt.Errorf("время варианта %q должно быть в формате HH:MM: %w", label, err)
			}
		}
		id, err := randomID()
		if err != nil {
			return Meetup{}, err
		}
		clean = append(clean, Option{ID: id, Label: clip(label, 160), DateISO: o.DateISO, Time: t})
		end := d.Add(24 * time.Hour) // end of that calendar day
		if end.After(latest) {
			latest = end
		}
	}
	now = now.UTC()
	m := Meetup{Owner: owner, Options: clean, Notes: clip(strings.TrimSpace(notes), 400), CreatedAt: now, UpdatedAt: now, ExpiresAt: latest.Add(24 * time.Hour).UTC()}
	id, err := randomID()
	if err != nil {
		return Meetup{}, err
	}
	m.ID = id
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Meetups = append(s.disk.Meetups, m)
	if err := s.saveLocked(); err != nil {
		return Meetup{}, err
	}
	return m, nil
}

func (s *Store) Get(owner, id string) (Meetup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.byIDLocked(id)
	if i < 0 {
		return Meetup{}, ErrNotFound
	}
	if s.disk.Meetups[i].Owner != owner {
		return Meetup{}, ErrOwner
	}
	return s.disk.Meetups[i], nil
}

// ActiveForOwner returns owner's most recently created, not-yet-closed
// meetup — used when an agent tool call omits an explicit id because the
// organizer just says "как там настолки".
func (s *Store) ActiveForOwner(owner string) (Meetup, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Meetups) - 1; i >= 0; i-- {
		if s.disk.Meetups[i].Owner == owner && !s.disk.Meetups[i].Closed {
			return s.disk.Meetups[i], true
		}
	}
	return Meetup{}, false
}

func (s *Store) AttachPoll(owner, id, groupID, pollID string) (Meetup, error) {
	return s.update(owner, id, func(m *Meetup) { m.GroupID, m.PollID = groupID, pollID })
}

func (s *Store) AttachSite(owner, id, slug string) (Meetup, error) {
	return s.update(owner, id, func(m *Meetup) { m.SiteSlug = slug })
}

// Choose records the organizer's pick. optionID must be one of the
// meetup's own options.
func (s *Store) Choose(owner, id, optionID string) (Meetup, error) {
	return s.update(owner, id, func(m *Meetup) {
		m.ChosenID, m.Closed = optionID, true
	}, func(m Meetup) error {
		for _, o := range m.Options {
			if o.ID == optionID {
				return nil
			}
		}
		return errors.New("неизвестный вариант вечера")
	})
}

func (s *Store) update(owner, id string, apply func(*Meetup), checks ...func(Meetup) error) (Meetup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.byIDLocked(id)
	if i < 0 {
		return Meetup{}, ErrNotFound
	}
	if s.disk.Meetups[i].Owner != owner {
		return Meetup{}, ErrOwner
	}
	for _, check := range checks {
		if err := check(s.disk.Meetups[i]); err != nil {
			return Meetup{}, err
		}
	}
	apply(&s.disk.Meetups[i])
	s.disk.Meetups[i].UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return Meetup{}, err
	}
	return s.disk.Meetups[i], nil
}

// DeleteAll removes owner's own meetups ("мои данные" — задача 41's
// convention). It never touches a meetup owned by anyone else.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.disk.Meetups[:0]
	removed := 0
	for _, m := range s.disk.Meetups {
		if m.Owner == owner {
			removed++
			continue
		}
		kept = append(kept, m)
	}
	s.disk.Meetups = kept
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

func (s *Store) byIDLocked(id string) int {
	for i := range s.disk.Meetups {
		if s.disk.Meetups[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "boardgames", s.disk)
}

func randomID() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("boardgames: random id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
