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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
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
	// LinkWidget holds "chatID:messageID" for the task's live Telegram status
	// Widget (task 14), if any — at most one per task, kept current by editing
	// the same message rather than ever adding a second link.
	LinkWidget = "widget"

	// KindFollowup marks a lightweight, quietly-tracked intent (docs/tasks/03-proactive.md) —
	// "on the weekend I want to go to the movies" — as opposed to the zero-value
	// "deal" kind (task_create): something substantial with a plan, worth
	// mentioning in the "active tasks" prompt block. Followups are invisible
	// there; see Active/List below.
	KindFollowup = "followup"

	// KindCallMe marks a scheduled call to the person themselves (call_me,
	// docs/tasks/05-calls.md) — "call me at 7am", "call me once you hear
	// back". Like a followup, it has no plan and stays out of the "active
	// tasks" prompt block; unlike one, app.tickCallMe places an actual phone
	// call when NextCheck comes due instead of running Advance directly —
	// Advance only runs once the call itself is over, to react to how it went.
	KindCallMe = "call_me"

	// KindHold marks a «повиси на линии» call (hold_for_me, задача 15): Ziz
	// is on the phone to a call centre right now, walking the IVR and waiting
	// for an operator. Unlike followup/call_me it IS shown among active deals
	// (the person is actively waiting on it) and its plan steps double as the
	// live status widget's stages; hold events drive it through Advance.
	KindHold = "hold"

	// KindRFQ is a parallel request for proposals (task 16). It is a normal
	// visible long-running deal, while internal/rfq owns its detailed venue
	// quotes and transport correlation.
	KindRFQ = "rfq"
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
	Kind    string `json:"kind,omitempty"` // "" (a deal, task_create) | KindFollowup
	Plan    []Step `json:"plan,omitempty"`
	Notes   []Note `json:"notes,omitempty"`
	Waiting string `json:"waiting,omitempty"` // what we're waiting on, in plain words; "" = waiting on nothing
	Links   []Link `json:"links,omitempty"`

	NextCheck        time.Time `json:"next_check,omitempty"`
	Deadline         time.Time `json:"deadline,omitempty"`
	DeadlineNotified bool      `json:"deadline_notified,omitempty"` // the overdue nudge fires once, not every tick

	// Attempts/MaxAttempts back off a followup that had nothing to say yet
	// instead of checking again right away — see app.tickFollowup. Deals
	// (Kind == "") manage their own NextCheck via task_update instead.
	Attempts    int `json:"attempts,omitempty"`
	MaxAttempts int `json:"max_attempts,omitempty"`

	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// IsFollowup reports whether this is a lightweight tracked intent rather
// than a substantial deal.
func (t Task) IsFollowup() bool { return t.Kind == KindFollowup }

// Store keeps every person's tasks in data/tasks.json, encrypted — a task's
// goal/plan is free text about the person's own affairs
// (docs/security-audit-2026-11.md №12).
type Store struct {
	mu    sync.Mutex
	path  string
	dir   string
	key   []byte
	tasks []*Task
	now   func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "tasks.json"); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "tasks.json"), dir: dir, key: append([]byte(nil), key...), now: time.Now}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "task", backupDir, &s.tasks); err != nil {
		return nil, fmt.Errorf("tasks.json: %w", err)
	}
	return s, nil
}

func (s *Store) save() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return crypt.SaveJSON(s.path, s.key, "task", s.tasks)
}

// Create starts a new active deal for owner.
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

// CreateFollowup starts a lightweight tracked intent: no plan, just
// something to check on at checkAt. why (optional) becomes its first note —
// context for Ziz's own future self, never shown to the person up front.
func (s *Store) CreateFollowup(owner, what, why string, checkAt time.Time, maxAttempts int) (Task, error) {
	if owner == "" || what == "" {
		return Task{}, errors.New("owner and what are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Task{ID: newID(), Owner: owner, Goal: what, Status: StatusActive, Kind: KindFollowup,
		NextCheck: checkAt, MaxAttempts: maxAttempts, Created: now, Updated: now}
	if why != "" {
		t.Notes = append(t.Notes, Note{At: now, Text: why})
	}
	s.tasks = append(s.tasks, t)
	return *t, s.save()
}

// CreateHold starts a live «повиси на линии» deal (hold_for_me): goal is
// what the person needs from the operator, plan carries the fixed stages the
// status widget shows (dial → menu → queue → connect).
func (s *Store) CreateHold(owner, goal string, plan []Step) (Task, error) {
	if owner == "" || goal == "" {
		return Task{}, errors.New("owner and goal are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Task{ID: newID(), Owner: owner, Goal: goal, Status: StatusActive, Kind: KindHold, Plan: plan, Created: now, Updated: now}
	s.tasks = append(s.tasks, t)
	return *t, s.save()
}

// CreateRFQ starts the parent task for a request for proposals. The RFQ data
// itself is kept separately in data/rfq.json because it contains many venue
// replies rather than a generic task note.
func (s *Store) CreateRFQ(owner, goal string, plan []Step) (Task, error) {
	if owner == "" || goal == "" {
		return Task{}, errors.New("owner and goal are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Task{ID: newID(), Owner: owner, Goal: goal, Status: StatusActive, Kind: KindRFQ, Plan: plan, Created: now, Updated: now}
	s.tasks = append(s.tasks, t)
	return *t, s.save()
}

// CreateCallMe schedules Ziz to phone the person themselves at at, instead
// of writing — "call me at 7am", "call me once you hear back". No plan, just
// a goal (what to say on the call) and a single check time.
func (s *Store) CreateCallMe(owner, purpose string, at time.Time) (Task, error) {
	if owner == "" || purpose == "" {
		return Task{}, errors.New("owner and purpose are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Task{ID: newID(), Owner: owner, Goal: purpose, Status: StatusActive, Kind: KindCallMe, NextCheck: at, Created: now, Updated: now}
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

// List returns owner's deals — plain deals and live hold calls, the kinds a
// person actively waits on (not followups/call_me — see ListFollowups),
// most recently updated first.
func (s *Store) List(owner string) []Task { return s.listByKind(owner, "", KindHold, KindRFQ) }

// ListFollowups returns owner's tracked intents (any status), most recently
// updated first — Ziz's own introspection, not really a person-facing list.
func (s *Store) ListFollowups(owner string) []Task { return s.listByKind(owner, KindFollowup) }

func (s *Store) listByKind(owner string, kinds ...string) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Task
	for _, t := range s.tasks {
		if t.Owner == owner && slices.Contains(kinds, t.Kind) {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Task) int { return b.Updated.Compare(a.Updated) })
	return out
}

// Active returns owner's non-terminal deals, most recently updated first,
// capped at limit — for the system prompt's compact "active tasks" block.
// Followups stay invisible there; they're meant to be quiet (docs/tasks/03-proactive.md).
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

func (s *Store) RemoveLink(id, kind, ref string) error {
	_, err := s.Update(id, func(t *Task) {
		t.Links = slices.DeleteFunc(t.Links, func(l Link) bool { return l.Kind == kind && l.Ref == ref })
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
