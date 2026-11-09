// Package task keeps Ziz's multi-day efforts alive across messages and
// restarts: "find me a barber for Saturday and book it" has a goal, a plan,
// what's already done, what we're waiting on, and when to check again. See
// docs/tasks/10-long-tasks.md.
//
// This package is the data layer only (storage + queries); the engine that
// actually moves a task forward (internal/agent.Agent.Advance) and the hooks
// that trigger it (outreach replies, call results, scheduler ticks) live
// elsewhere, same split as internal/outreach vs internal/app.
package task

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
	StatusActive          = "active"
	StatusWaitingUser     = "waiting_user"
	StatusWaitingExternal = "waiting_external"
	StatusDone            = "done"
	StatusFailed          = "failed"
	StatusCancelled       = "cancelled"

	LinkOutreach = "outreach"
	LinkCall     = "call"
	LinkBrowser  = "browser" // task 4 (cloud browser), not wired yet
	LinkReminder = "reminder"
	LinkTicket   = "ticket" // task 11 (billing), not wired yet
)

// Terminal reports whether a status means the task no longer moves on its own.
func Terminal(status string) bool {
	return status == StatusDone || status == StatusFailed || status == StatusCancelled
}

type Step struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type Note struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type Link struct {
	Kind string `json:"kind"` // LinkOutreach | LinkCall | LinkBrowser | LinkReminder | LinkTicket
	Ref  string `json:"ref"`  // the other system's id (outreach thread id, reminder id, …)
}

type Task struct {
	ID      string `json:"id"`
	Owner   string `json:"owner"` // chat handle
	Goal    string `json:"goal"`
	Status  string `json:"status"`
	Plan    []Step `json:"plan,omitempty"`
	Notes   []Note `json:"notes,omitempty"`
	Waiting string `json:"waiting,omitempty"` // what we're waiting on, in plain words; "" = waiting on nothing
	Links   []Link `json:"links,omitempty"`

	NextCheck        time.Time `json:"next_check,omitempty"`
	Deadline         time.Time `json:"deadline,omitempty"`
	DeadlineNotified bool      `json:"deadline_notified,omitempty"` // the overdue nudge fires once, not every tick

	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// Store keeps every person's tasks in data/tasks.json, atomic-write like
// internal/outreach and internal/calendar.
type Store struct {
	mu    sync.Mutex
	path  string
	tasks []*Task
	now   func() time.Time
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "tasks.json"), now: time.Now}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.tasks); err != nil {
		return nil, fmt.Errorf("tasks.json: %w", err)
	}
	return s, nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.tasks, "", "  ")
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

// Create starts a new active task for owner.
func (s *Store) Create(owner, goal string, plan []Step, deadline time.Time) (Task, error) {
	if owner == "" || goal == "" {
		return Task{}, errors.New("owner and goal are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Task{ID: newID(), Owner: owner, Goal: goal, Status: StatusActive, Plan: plan, Deadline: deadline, Created: now, Updated: now}
	s.tasks = append(s.tasks, t)
	return *t, s.save()
}

// Get looks up one task by ID, regardless of owner — for internal callers
// (the advance engine, the scheduler) that already know the ID. Tool-facing
// callers must additionally check Task.Owner themselves.
func (s *Store) Get(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.findLocked(id)
	if t == nil {
		return Task{}, fmt.Errorf("дело %s не найдено", id)
	}
	return *t, nil
}

// List returns owner's tasks, most recently updated first.
func (s *Store) List(owner string) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Task
	for _, t := range s.tasks {
		if t.Owner == owner {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Task) int { return b.Updated.Compare(a.Updated) })
	return out
}

// Active returns owner's non-terminal tasks, most recently updated first,
// capped at limit — for the system prompt's compact "active tasks" block.
func (s *Store) Active(owner string, limit int) []Task {
	all := s.List(owner)
	out := make([]Task, 0, min(limit, len(all)))
	for _, t := range all {
		if Terminal(t.Status) {
			continue
		}
		out = append(out, t)
		if len(out) == limit {
			break
		}
	}
	return out
}

// Update applies mutate to the task and persists it. mutate must not change
// t.ID or t.Owner.
func (s *Store) Update(id string, mutate func(*Task)) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.findLocked(id)
	if t == nil {
		return Task{}, fmt.Errorf("дело %s не найдено", id)
	}
	mutate(t)
	t.Updated = s.now()
	return *t, s.save()
}

// AddLink records that an outreach thread, call or reminder was started as
// part of this task — so a later event on that thread/call/reminder can find
// its way back here (see FindByLink).
func (s *Store) AddLink(id, kind, ref string) error {
	_, err := s.Update(id, func(t *Task) {
		for _, l := range t.Links {
			if l.Kind == kind && l.Ref == ref {
				return // already linked
			}
		}
		t.Links = append(t.Links, Link{Kind: kind, Ref: ref})
	})
	return err
}

// FindByLink finds the (non-terminal) task that owns a given outreach
// thread/call/reminder reference, if any.
func (s *Store) FindByLink(kind, ref string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if Terminal(t.Status) {
			continue
		}
		for _, l := range t.Links {
			if l.Kind == kind && l.Ref == ref {
				return *t, true
			}
		}
	}
	return Task{}, false
}

// Due returns non-terminal tasks whose NextCheck has passed.
func (s *Store) Due(now time.Time) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Task
	for _, t := range s.tasks {
		if !Terminal(t.Status) && !t.NextCheck.IsZero() && !t.NextCheck.After(now) {
			out = append(out, *t)
		}
	}
	return out
}

// Overdue returns non-terminal tasks past their deadline that haven't been
// flagged yet (DeadlineNotified) — the nudge fires once, not every tick.
func (s *Store) Overdue(now time.Time) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Task
	for _, t := range s.tasks {
		if !Terminal(t.Status) && !t.Deadline.IsZero() && t.Deadline.Before(now) && !t.DeadlineNotified {
			out = append(out, *t)
		}
	}
	return out
}

// Cancel marks a task cancelled with a closing note. Callers that need to
// also close linked outreach threads do so themselves (internal/task has no
// outreach dependency) — see internal/agent/business.go's task_cancel tool.
func (s *Store) Cancel(id, note string) (Task, error) {
	return s.Update(id, func(t *Task) {
		t.Status = StatusCancelled
		if note != "" {
			t.Notes = append(t.Notes, Note{At: s.now(), Text: note})
		}
	})
}

// Done marks a task finished with a closing note.
func (s *Store) Done(id, note string) (Task, error) {
	return s.Update(id, func(t *Task) {
		t.Status = StatusDone
		if note != "" {
			t.Notes = append(t.Notes, Note{At: s.now(), Text: note})
		}
	})
}

func (s *Store) findLocked(id string) *Task {
	for _, t := range s.tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "d" + hex.EncodeToString(b)
}
