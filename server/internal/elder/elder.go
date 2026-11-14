// Package elder stores profiles for задача 19 — «режим для старших»: people
// who talk to Ziz by an ordinary phone call rather than a messenger, plus
// the trusted relatives («помощники») who get short reports and alerts
// about them. See docs/architecture/elder.md and docs/tasks/todo/task-19.md.
//
// A profile is created only by an explicit action (a helper's chat message)
// and stays fully inactive until the elder herself answers three separate
// yes/no questions on a phone call (SetConsentArea) — Ziz never guesses that
// someone is "elderly" from how they write or talk, and a "да" to one
// question never implies the others.
package elder

import (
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

// Consent areas for SetConsentArea — each is asked and stored separately,
// see docs/architecture/elder.md.
const (
	AreaHelp   = "help"   // (а) Ziz may act for her: bookings, reminders, call a relative
	AreaAlerts = "alerts" // (б) helpers may be told about a suspicious call or an emergency (fact+time only)
	AreaDigest = "digest" // (в) helpers get the evening summary and routine per-event reports
)

// Helper is one trusted relative: Name lets the elder say "позвони внуку
// Рауану" and have Ziz resolve it, Handle is where reports and the
// call-back request actually go (tg:/wa:/+7…).
type Helper struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}

// Reminder is one scheduled call Ziz places on its own, e.g. «вечерние
// таблетки» at 20:00 — see Store.Due.
type Reminder struct {
	ID     string `json:"id"`
	Time   string `json:"time"` // "HH:MM" local
	Text   string `json:"text"`
	Paused bool   `json:"paused,omitempty"` // see maxConsecutiveMisses; a helper lifts this with Store.ResumeReminder
}

// Elder is one person using the simplified, phone-call persona. Phone
// doubles as the chat handle Ziz uses for her own (otherwise empty) history,
// the same way any other handle would.
type Elder struct {
	Phone    string     `json:"phone"`
	Name     string     `json:"name"`
	Language string     `json:"language"` // "ru" | "kk"
	Helpers  []Helper   `json:"helpers"`
	Schedule []Reminder `json:"schedule,omitempty"`
	Notes    string     `json:"notes,omitempty"`

	// Three independent consents — all false until she says yes to that
	// specific question on the consent call. See AreaHelp/AreaAlerts/AreaDigest.
	ConsentHelp   bool      `json:"consent_help"`
	ConsentAlerts bool      `json:"consent_alerts"`
	ConsentDigest bool      `json:"consent_digest"`
	ConsentAt     time.Time `json:"consent_at,omitempty"` // when ConsentHelp last turned true

	Added   time.Time `json:"added"`
	AddedBy string    `json:"added_by"` // helper handle that created the profile
}

type record struct {
	Elder
	Missed   map[string]int    `json:"missed,omitempty"`    // reminder id -> consecutive no-answer count
	LastSent map[string]string `json:"last_sent,omitempty"` // reminder id -> date (YYYY-MM-DD) already handled today
}

type disk struct {
	Elders []record `json:"elders"`
}

// Store writes data/elders.json atomically with owner-only permissions.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "elders.json")}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("elders.json: %w", err)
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

// Add creates a new profile. All three consents always start false: a
// helper adding their mother does not, by itself, let Ziz act on her
// behalf or tell anyone anything about her — see SetConsentArea.
func (s *Store) Add(e Elder) (Elder, error) {
	e, err := normalize(e)
	if err != nil {
		return Elder{}, err
	}
	e.ConsentHelp, e.ConsentAlerts, e.ConsentDigest, e.ConsentAt = false, false, false, time.Time{}
	if e.Added.IsZero() {
		e.Added = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexLocked(e.Phone) >= 0 {
		return Elder{}, fmt.Errorf("уже есть профиль для %s", e.Phone)
	}
	s.disk.Elders = append(s.disk.Elders, record{Elder: e})
	return copyElder(e), s.saveLocked()
}

// SetConsentArea records the elder's own yes/no for one of AreaHelp /
// AreaAlerts / AreaDigest — from the voice consent call, or from her later
// revoking one area mid-conversation (see internal/agent/elder.go).
func (s *Store) SetConsentArea(phone, area string, consent bool, at time.Time) error {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return errors.New("elder not found")
	}
	e := &s.disk.Elders[i].Elder
	switch area {
	case AreaHelp:
		e.ConsentHelp = consent
		if consent {
			e.ConsentAt = at
		}
	case AreaAlerts:
		e.ConsentAlerts = consent
	case AreaDigest:
		e.ConsentDigest = consent
	default:
		return fmt.Errorf("unknown consent area %q", area)
	}
	return s.saveLocked()
}

// FindByPhone looks up a profile by phone number, in whatever shape it
// arrives (digits, +7…, 8…).
func (s *Store) FindByPhone(phone string) (Elder, bool) {
	phone = normalizePhone(phone)
	if phone == "" {
		return Elder{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(phone); i >= 0 {
		return copyElder(s.disk.Elders[i].Elder), true
	}
	return Elder{}, false
}

// List returns the elders a helper may see, alphabetically by name.
func (s *Store) List(helper string) []Elder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Elder
	for _, r := range s.disk.Elders {
		for _, h := range r.Helpers {
			if h.Handle == helper {
				out = append(out, copyElder(r.Elder))
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Helpers returns just the handles, for notifying all of them at once.
func Helpers(e Elder) []string {
	out := make([]string, 0, len(e.Helpers))
	for _, h := range e.Helpers {
		out = append(out, h.Handle)
	}
	return out
}

func (s *Store) indexLocked(phone string) int {
	for i := range s.disk.Elders {
		if s.disk.Elders[i].Phone == phone {
			return i
		}
	}
	return -1
}

func normalize(e Elder) (Elder, error) {
	e.Phone = normalizePhone(e.Phone)
	e.Name = strings.TrimSpace(e.Name)
	e.Notes = strings.TrimSpace(e.Notes)
	if e.Phone == "" || e.Name == "" {
		return Elder{}, errors.New("phone and name are required")
	}
	if len(e.Helpers) == 0 {
		return Elder{}, errors.New("at least one helper is required")
	}
	switch strings.ToLower(e.Language) {
	case "kk", "kz":
		e.Language = "kk"
	default:
		e.Language = "ru"
	}
	for i := range e.Helpers {
		e.Helpers[i].Handle = strings.TrimSpace(e.Helpers[i].Handle)
		e.Helpers[i].Name = strings.TrimSpace(e.Helpers[i].Name)
		if e.Helpers[i].Handle == "" {
			return Elder{}, errors.New("helper handle is required")
		}
	}
	return e, nil
}

func copyElder(e Elder) Elder {
	e.Helpers = append([]Helper(nil), e.Helpers...)
	e.Schedule = append([]Reminder(nil), e.Schedule...)
	return e
}

// normalizePhone mirrors config.NormalizeHandle's digit handling without
// importing internal/config, so this package stays a leaf dependency.
func normalizePhone(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if d == "" {
		return ""
	}
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	return "+" + d
}

// NormalizePhone exposes the same normalization for callers outside this
// package (voice incoming-call lookup, agent tools).
func NormalizePhone(phone string) string { return normalizePhone(phone) }
