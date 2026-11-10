// Package ticket persists the small, privacy-scoped handoff queue for human operators.
package ticket

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	StatusNew         = "new"
	StatusTaken       = "taken"
	StatusWaitingUser = "waiting_user"
	StatusAI          = "ai"
	StatusDone        = "done"
	StatusCancelled   = "cancelled"
)

func Terminal(status string) bool {
	return status == StatusDone || status == StatusCancelled || status == StatusAI
}

type Message struct {
	From     string    `json:"from"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Internal bool      `json:"internal,omitempty"`
}
type Ticket struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`
	Summary   string    `json:"summary"`
	Context   string    `json:"context"`
	Urgency   string    `json:"urgency,omitempty"`
	Status    string    `json:"status"`
	Operator  string    `json:"operator,omitempty"`
	Messages  []Message `json:"messages,omitempty"`
	Created   time.Time `json:"created"`
	Taken     time.Time `json:"taken,omitempty"`
	Closed    time.Time `json:"closed,omitempty"`
	Rating    int       `json:"rating,omitempty"`
	TaskID    string    `json:"task_id,omitempty"`
	Reminded  bool      `json:"reminded,omitempty"`
	Announced bool      `json:"announced,omitempty"`
}
type Store struct {
	mu      sync.Mutex
	path    string
	tickets []Ticket
	now     func() time.Time
}

func Open(dir string) (*Store, error) {
	if e := os.MkdirAll(dir, 0o700); e != nil {
		return nil, e
	}
	s := &Store{path: filepath.Join(dir, "tickets.json"), now: time.Now}
	b, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &s.tickets); e != nil {
		return nil, fmt.Errorf("tickets.json: %w", e)
	}
	return s, nil
}
func (s *Store) saveLocked() error {
	b, e := json.MarshalIndent(s.tickets, "", "  ")
	if e != nil {
		return e
	}
	tmp := s.path + ".tmp"
	if e = os.WriteFile(tmp, b, 0o600); e != nil {
		return e
	}
	return os.Rename(tmp, s.path)
}
func copyTicket(t Ticket) Ticket { t.Messages = slices.Clone(t.Messages); return t }
func id() string                 { b := make([]byte, 6); _, _ = rand.Read(b); return "t_" + hex.EncodeToString(b) }
func (s *Store) Create(t Ticket) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Owner == "" || t.Summary == "" {
		return Ticket{}, errors.New("ticket owner and summary are required")
	}
	t.ID = id()
	t.Status = StatusNew
	t.Created = s.now()
	s.tickets = append(s.tickets, t)
	return copyTicket(t), s.saveLocked()
}
func (s *Store) Get(id string) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tickets {
		if t.ID == id {
			return copyTicket(t), nil
		}
	}
	return Ticket{}, errors.New("ticket not found")
}
func (s *Store) OpenFor(owner string) (Ticket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.tickets) - 1; i >= 0; i-- {
		t := s.tickets[i]
		if t.Owner == owner && !Terminal(t.Status) {
			return copyTicket(t), true
		}
	}
	return Ticket{}, false
}
func (s *Store) Take(id, operator string) (Ticket, error) {
	return s.Update(id, func(t *Ticket) error {
		if t.Status != StatusNew {
			return errors.New("ticket is not new")
		}
		t.Status = StatusTaken
		t.Operator = operator
		t.Taken = s.now()
		return nil
	})
}
func (s *Store) AddMessage(id string, m Message) (Ticket, error) {
	return s.Update(id, func(t *Ticket) error {
		if Terminal(t.Status) {
			return errors.New("ticket is closed")
		}
		m.At = s.now()
		t.Messages = append(t.Messages, m)
		if m.From == t.Owner {
			t.Status = StatusTaken
		}
		return nil
	})
}
func (s *Store) Close(id, status, summary string) (Ticket, error) {
	if status != StatusDone && status != StatusCancelled {
		return Ticket{}, errors.New("invalid closing status")
	}
	return s.Update(id, func(t *Ticket) error {
		if Terminal(t.Status) {
			return errors.New("ticket is already closed")
		}
		t.Status = status
		t.Closed = s.now()
		if summary != "" {
			t.Messages = append(t.Messages, Message{From: t.Operator, Text: summary, At: t.Closed})
		}
		return nil
	})
}

// ReturnToAI releases the live-chat mode without saying the request was completed.
func (s *Store) ReturnToAI(id, operator string) (Ticket, error) {
	return s.Update(id, func(t *Ticket) error {
		if Terminal(t.Status) {
			return errors.New("ticket is already closed")
		}
		if t.Operator != operator {
			return errors.New("ticket belongs to another operator")
		}
		t.Status, t.Closed = StatusAI, s.now()
		return nil
	})
}
func (s *Store) Rate(owner, id string, rating int) (Ticket, error) {
	if rating < 1 || rating > 5 {
		return Ticket{}, errors.New("rating must be 1..5")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tickets {
		t := &s.tickets[i]
		if t.ID == id && t.Owner == owner && Terminal(t.Status) {
			t.Rating = rating
			return copyTicket(*t), s.saveLocked()
		}
	}
	return Ticket{}, errors.New("ticket not found")
}
func (s *Store) Update(id string, fn func(*Ticket) error) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tickets {
		if s.tickets[i].ID == id {
			if e := fn(&s.tickets[i]); e != nil {
				return Ticket{}, e
			}
			return copyTicket(s.tickets[i]), s.saveLocked()
		}
	}
	return Ticket{}, errors.New("ticket not found")
}
func (s *Store) UnclaimedBefore(at time.Time) []Ticket {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Ticket
	for i := range s.tickets {
		t := &s.tickets[i]
		if t.Status == StatusNew && !t.Reminded && !t.Created.After(at) {
			t.Reminded = true
			out = append(out, copyTicket(*t))
		}
	}
	if len(out) > 0 {
		_ = s.saveLocked()
	}
	return out
}
func (s *Store) Unannounced() []Ticket {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Ticket
	for i := range s.tickets {
		t := &s.tickets[i]
		if !t.Announced {
			t.Announced = true
			out = append(out, copyTicket(*t))
		}
	}
	if len(out) > 0 {
		_ = s.saveLocked()
	}
	return out
}
