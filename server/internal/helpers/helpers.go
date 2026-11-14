// Package helpers implements задача 24 — «мини-помощники»: a personal
// tracker Ziz creates from a stated goal («ем как попало», «хочу ходить в
// зал», «не могу сосредоточиться»), that writes first on its own schedule,
// keeps a short journal and shows progress at a public, unguessable
// /h/<slug> link. See docs/architecture/helpers.md.
//
// data/helpers.json holds every owner's helpers in one file, atomic write
// (temp+rename, 0600) under a mutex — same shape as people.json/elders.json.
// A helper's journal (Entries) lives inline: check-ins are short text, not
// photos (an incoming meal photo is classified once and only the resulting
// note is kept — see mealphoto.go), so one file stays small even after
// months of daily entries.
package helpers

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kind is a closed vocabulary — a "custom" helper still picks one of these
// behaviours server-side (ValidateCustom), the model never invents a new one.
type Kind string

const (
	Meal   Kind = "meal"   // Трекер питания
	Gym    Kind = "gym"    // Напарник по залу
	Focus  Kind = "focus"  // Фокус-спринты
	Custom Kind = "custom" // свой помощник из свободного описания
)

// Entry is one journal record. Done is only meaningful for Gym ("сходил" vs
// "пропустил") and feeds the streak shown on the progress page.
type Entry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Done bool      `json:"done,omitempty"`
}

// Helper is one personal mini-assistant.
type Helper struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug"` // /h/<slug>, unguessable
	Owner        string   `json:"owner"`
	Kind         Kind     `json:"kind"`
	Name         string   `json:"name"`
	Icon         string   `json:"icon"` // one emoji
	Goal         string   `json:"goal"`
	Instructions string   `json:"instructions"`       // short, private: what to say/ask at check-in
	CheckinTimes []string `json:"checkin_times"`      // "HH:MM", local, deduplicated
	Weekdays     []int    `json:"weekdays,omitempty"` // 0=Sun..6=Sat; empty = every day

	Paused    bool      `json:"paused"`
	CreatedAt time.Time `json:"created_at"`
	Entries   []Entry   `json:"entries,omitempty"`
}

type disk struct {
	Helpers []Helper `json:"helpers"`
	// DailyMsg caps proactive check-in messages per owner per local day
	// (ZIZ_HELPERS_MAX_DAY) — shared across all of one owner's helpers, the
	// same idea as store.AllowProactive but kept local to this package so
	// it needs no changes to internal/store.
	DailyMsg map[string]dailyCount `json:"daily_msg,omitempty"`
}

type dailyCount struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// Store writes data/helpers.json atomically with owner-only permissions.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
	now  func() time.Time
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "helpers.json"), now: time.Now}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("helpers.json: %w", err)
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.disk, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Create adds a new helper, enforcing perUser active (non-deleted) helpers.
func (s *Store) Create(h Helper, perUser int) (Helper, error) {
	h.Owner = strings.TrimSpace(h.Owner)
	h.Name = strings.TrimSpace(h.Name)
	if h.Owner == "" || h.Name == "" {
		return Helper{}, errors.New("owner and name are required")
	}
	switch h.Kind {
	case Meal, Gym, Focus, Custom:
	default:
		return Helper{}, fmt.Errorf("unknown kind %q", h.Kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	active := 0
	for _, existing := range s.disk.Helpers {
		if existing.Owner == h.Owner {
			active++
		}
	}
	if active >= perUser {
		return Helper{}, fmt.Errorf("можно завести не больше %d помощников — удали или поставь на паузу один из старых", perUser)
	}
	id, err := randomID("hlp_")
	if err != nil {
		return Helper{}, err
	}
	slug, err := randomID("")
	if err != nil {
		return Helper{}, err
	}
	h.ID, h.Slug, h.Entries = id, slug, nil
	if h.CreatedAt.IsZero() {
		h.CreatedAt = s.nowFn()
	}
	s.disk.Helpers = append(s.disk.Helpers, h)
	return h, s.saveLocked()
}

// List returns one owner's helpers, oldest first.
func (s *Store) List(owner string) []Helper {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Helper
	for _, h := range s.disk.Helpers {
		if h.Owner == owner {
			out = append(out, copyHelper(h))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Get returns one owner's helper by id.
func (s *Store) Get(owner, id string) (Helper, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(owner, id); i >= 0 {
		return copyHelper(s.disk.Helpers[i]), true
	}
	return Helper{}, false
}

// FindBySlug looks a helper up by its public slug, regardless of owner —
// used only by the read-only progress page.
func (s *Store) FindBySlug(slug string) (Helper, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.disk.Helpers {
		if h.Slug == slug {
			return copyHelper(h), true
		}
	}
	return Helper{}, false
}

// SetPaused pauses or resumes proactive check-ins; the journal and progress
// page remain untouched either way.
func (s *Store) SetPaused(owner, id string, paused bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(owner, id)
	if i < 0 {
		return errors.New("помощник не найден")
	}
	s.disk.Helpers[i].Paused = paused
	return s.saveLocked()
}

// Delete removes a helper and its journal permanently.
func (s *Store) Delete(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(owner, id)
	if i < 0 {
		return errors.New("помощник не найден")
	}
	s.disk.Helpers = append(s.disk.Helpers[:i], s.disk.Helpers[i+1:]...)
	return s.saveLocked()
}

func (s *Store) indexLocked(owner, id string) int {
	for i := range s.disk.Helpers {
		if s.disk.Helpers[i].Owner == owner && s.disk.Helpers[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) nowFn() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func copyHelper(h Helper) Helper {
	h.CheckinTimes = append([]string(nil), h.CheckinTimes...)
	h.Weekdays = append([]int(nil), h.Weekdays...)
	h.Entries = append([]Entry(nil), h.Entries...)
	return h
}

func randomID(prefix string) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}
