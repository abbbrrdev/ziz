// Package meetup stores group meeting decisions without sending messages or
// performing external actions. Every mutation is serialized and encrypted.
package meetup

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

var (
	ErrNotFound  = errors.New("meetup not found")
	ErrOrganizer = errors.New("only the organizer can change the meetup")
	ErrClosed    = errors.New("meetup voting is closed")
	ErrDeadline  = errors.New("invalid meetup deadline")
	ErrReminder  = errors.New("reminder unavailable")
)

// Slot is a poll choice; the ID is stable across a poll and selected by voters.
type Slot struct {
	ID       string    `json:"id"`
	StartsAt time.Time `json:"starts_at"`
}

// Input is the organizer's explicit information. Budget is per person in tenge.
type Input struct {
	GroupID      string   `json:"group_id"`
	Organizer    string   `json:"organizer"`
	Activity     string   `json:"activity"`
	District     string   `json:"district"`
	Budget       int64    `json:"budget"`
	Slots        []Slot   `json:"slots"`
	Participants []string `json:"participants,omitempty"`
}

// Meeting contains personal data and must never be logged in plaintext.
type Meeting struct {
	ID string `json:"id"`
	Input
	CreatedAt         time.Time                 `json:"created_at"`
	Deadline          time.Time                 `json:"deadline"`
	Votes             map[string]string         `json:"votes"`
	VoterNames        map[string]string         `json:"voter_names,omitempty"`
	RSVPPollID        string                    `json:"rsvp_poll_id,omitempty"`
	Attendance        map[string]bool           `json:"attendance,omitempty"`
	CalendarAttempted map[string]bool           `json:"calendar_attempted,omitempty"`
	CalendarEvents    map[string]CalendarRecord `json:"calendar_events,omitempty"`
	Closed            bool                      `json:"closed"`
	Cancelled         bool                      `json:"cancelled"`
	ReminderSent      bool                      `json:"reminder_sent"`
	EventThreeSent    bool                      `json:"event_three_sent,omitempty"`
	EventHalfSent     bool                      `json:"event_half_sent,omitempty"`
	ChosenSlot        string                    `json:"chosen_slot,omitempty"`
	PollID            string                    `json:"poll_id,omitempty"`
	Venues            []Venue                   `json:"venues,omitempty"`
	SelectedVenue     string                    `json:"selected_venue,omitempty"`
}
type disk struct {
	Meetings          map[string]Meeting   `json:"meetings"`
	LastGroupReminder map[string]time.Time `json:"last_group_reminder"`
	DeletedGroups     map[string]bool      `json:"deleted_groups,omitempty"`
}
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	data disk
}

// Open opens the encrypted store; no key or corrupt data fails closed.
func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "meetup.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "meetup.json"), key: append([]byte(nil), key...), data: disk{Meetings: map[string]Meeting{}, LastGroupReminder: map[string]time.Time{}, DeletedGroups: map[string]bool{}}}
	if err := crypt.LoadJSON(s.path, s.key, "meetup", &s.data); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("meetup: %w", err)
	}
	if s.data.Meetings == nil {
		s.data.Meetings = map[string]Meeting{}
	}
	if s.data.LastGroupReminder == nil {
		s.data.LastGroupReminder = map[string]time.Time{}
	}
	if s.data.DeletedGroups == nil {
		s.data.DeletedGroups = map[string]bool{}
	}
	return s, nil
}

// Deadline picks 24h from now or 24h before the earliest candidate, whichever
// is earlier. When it has already passed, an organizer must provide later slots.
func Deadline(now time.Time, slots []Slot) (time.Time, error) {
	if now.IsZero() || len(slots) < 2 || len(slots) > 4 {
		return time.Time{}, ErrDeadline
	}
	earliest := time.Time{}
	ids := map[string]bool{}
	for _, slot := range slots {
		if strings.TrimSpace(slot.ID) == "" || ids[slot.ID] || !slot.StartsAt.After(now) {
			return time.Time{}, ErrDeadline
		}
		ids[slot.ID] = true
		if earliest.IsZero() || slot.StartsAt.Before(earliest) {
			earliest = slot.StartsAt
		}
	}
	deadline := now.Add(24 * time.Hour)
	if d := earliest.Add(-24 * time.Hour); d.Before(deadline) {
		deadline = d
	}
	if !deadline.After(now) {
		return time.Time{}, ErrDeadline
	}
	return deadline.UTC(), nil
}
func validInput(in Input) bool {
	return strings.TrimSpace(in.GroupID) != "" && strings.TrimSpace(in.Organizer) != "" && strings.TrimSpace(in.Activity) != "" && strings.TrimSpace(in.District) != "" && in.Budget >= 0 && len(in.Activity) <= 300 && len(in.District) <= 300
}
func clone(m Meeting) Meeting {
	m.Slots = append([]Slot(nil), m.Slots...)
	m.Venues = append([]Venue(nil), m.Venues...)
	m.Participants = append([]string(nil), m.Participants...)
	v := map[string]string{}
	for k, val := range m.Votes {
		v[k] = val
	}
	m.Votes = v
	n := make(map[string]string, len(m.VoterNames))
	for k, val := range m.VoterNames {
		n[k] = val
	}
	m.VoterNames = n
	m.Attendance = cloneBools(m.Attendance)
	m.CalendarAttempted = cloneBools(m.CalendarAttempted)
	records := make(map[string]CalendarRecord, len(m.CalendarEvents))
	for k, val := range m.CalendarEvents {
		records[k] = val
	}
	m.CalendarEvents = records
	return m
}
func (s *Store) save() error { return crypt.SaveJSON(s.path, s.key, "meetup", s.data) }

// mutate snapshots state before save, so an I/O failure cannot authorize an
// in-memory transition that was never durably recorded.
func (s *Store) mutate(fn func() error) error {
	b, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	if err = fn(); err != nil {
		return err
	}
	if err = s.save(); err != nil {
		var previous disk
		_ = json.Unmarshal(b, &previous)
		s.data = previous
		return err
	}
	return nil
}
func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Create starts a poll with exact organizer, group and 2–4 future slots.
func (s *Store) Create(in Input, now time.Time) (Meeting, error) {
	if !validInput(in) {
		return Meeting{}, errors.New("incomplete meetup")
	}
	deadline, err := Deadline(now, in.Slots)
	if err != nil {
		return Meeting{}, err
	}
	id, err := randomID()
	if err != nil {
		return Meeting{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.DeletedGroups[in.GroupID] {
		return Meeting{}, ErrClosed
	}
	m := Meeting{ID: id, Input: in, CreatedAt: now.UTC(), Deadline: deadline, Votes: map[string]string{}}
	m = clone(m)
	err = s.mutate(func() error { s.data.Meetings[id] = m; return nil })
	return clone(m), err
}

// Get returns an isolated copy only to a caller holding the matching group ID.
func (s *Store) Get(group, id string) (Meeting, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.data.Meetings[id]
	if !ok || group == "" || m.GroupID != group {
		return Meeting{}, false
	}
	return clone(m), true
}

// List returns isolated copies; it is intended for the server's due-work loop.
func (s *Store) List() []Meeting {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Meeting, 0, len(s.data.Meetings))
	for _, m := range s.data.Meetings {
		out = append(out, clone(m))
	}
	return out
}
func (s *Store) get(group, id string) (Meeting, error) {
	m, ok := s.data.Meetings[id]
	if !ok || group == "" || m.GroupID != group {
		return Meeting{}, ErrNotFound
	}
	return clone(m), nil
}
