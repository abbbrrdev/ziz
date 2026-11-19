package watch

import (
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// MinInterval is the floor for Watch.Interval — "не чаще раза в 15 мин на
// один watcher" — enforced at Store.Create regardless of what was asked.
const MinInterval = 15 * time.Minute

// jitterFraction spreads watches that share an interval across time
// instead of all firing together (±20% of Interval).
const jitterFraction = 0.2

var ErrNotFound = errors.New("наблюдение не найдено")

type disk struct {
	Watches map[string]*Watch `json:"watches"`
}

// Store persists data/watches.json atomically, same shape as
// internal/action and internal/task.
type Store struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
	disk disk
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "watches.json"), now: time.Now, disk: disk{Watches: map[string]*Watch{}}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, err
	}
	if s.disk.Watches == nil {
		s.disk.Watches = map[string]*Watch{}
	}
	return s, nil
}

// SetClock replaces the clock used for new watches. It is useful for callers
// that own a deterministic clock, such as scheduler tests.
func (s *Store) SetClock(now func() time.Time) {
	if now == nil {
		return
	}
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// Create validates w, clamps its interval to MinInterval, assigns an id and
// persists it. The first check happens right away (NextCheck == now).
func (s *Store) Create(w Watch) (Watch, error) {
	if err := w.Validate(); err != nil {
		return Watch{}, err
	}
	if w.Interval < MinInterval {
		w.Interval = MinInterval
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	w.ID = newID()
	w.CreatedAt = now
	w.NextCheck = now
	w.Enabled = true
	w.Seen = map[string]bool{}
	s.disk.Watches[w.ID] = &w
	if err := s.saveLocked(); err != nil {
		return Watch{}, err
	}
	return w, nil
}

// CountActive is the per-user limit check (ZIZ_WATCHERS_PER_USER).
func (s *Store) CountActive(owner string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for _, w := range s.disk.Watches {
		if w.Owner == owner && w.Active(now) {
			n++
		}
	}
	return n
}

// List returns owner's active watches, most recently created first.
func (s *Store) List(owner string) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var out []Watch
	for _, w := range s.disk.Watches {
		if w.Owner == owner && w.Active(now) {
			out = append(out, *w)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].CreatedAt.After(out[j-1].CreatedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Get looks up a single watch regardless of owner — callers that need the
// owner check (e.g. Cancel) do it themselves so they can tell "not found"
// from "found but not yours" apart.
func (s *Store) Get(id string) (Watch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return Watch{}, false
	}
	return *w, true
}

// FindActiveByQuery returns owner's active watches whose Query contains
// fragment (case-insensitive) — lets "хватит следить за аренду" resolve a
// watch from its own description, without the model tracking opaque ids.
func (s *Store) FindActiveByQuery(owner, fragment string) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	needle := strings.ToLower(strings.TrimSpace(fragment))
	var out []Watch
	for _, w := range s.disk.Watches {
		if w.Owner == owner && w.Active(now) && strings.Contains(strings.ToLower(w.Query), needle) {
			out = append(out, *w)
		}
	}
	return out
}

// Cancel disables id if it belongs to owner. Disabling (not deleting) keeps
// Hits/history around for a moment in case "останови" was a mistake, but
// Active() (and so Due/CountActive) treats it as gone immediately.
func (s *Store) Cancel(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok || w.Owner != owner {
		return ErrNotFound
	}
	w.Enabled = false
	return s.saveLocked()
}

// Due returns every still-active watch whose NextCheck has passed.
func (s *Store) Due(now time.Time) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Watch
	for _, w := range s.disk.Watches {
		if w.Active(now) && !w.NextCheck.After(now) {
			out = append(out, *w)
		}
	}
	return out
}

// Touch records a completed check and schedules the next one: Interval
// plus up to ±20% jitter, so watches sharing an interval spread out instead
// of all polling at once.
func (s *Store) Touch(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return ErrNotFound
	}
	w.LastCheck = now
	jitter := 1 + (rand.Float64()*2-1)*jitterFraction //nolint:gosec // scheduling jitter, not a secret
	w.NextCheck = now.Add(time.Duration(float64(w.Interval) * jitter))
	return s.saveLocked()
}

// NotifyBudgetLeft reports whether id can still send a notification today
// (ZIZ_WATCH_MAX_DAY), without consuming it.
func (s *Store) NotifyBudgetLeft(id string, now time.Time, maxPerDay int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return false
	}
	return !w.notifiedOutOfBudget(now, maxPerDay)
}

// Seen reports whether hash was already notified for id.
func (s *Store) Seen(id, hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return false
	}
	return w.Seen[hash]
}

// RecordMatch marks hash seen and bumps Hits/today's notified count — call
// only once a match was actually delivered to the person.
func (s *Store) RecordMatch(id, hash string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return ErrNotFound
	}
	if w.Seen == nil {
		w.Seen = map[string]bool{}
	}
	w.Seen[hash] = true
	w.Hits++
	w.bumpNotified(now)
	return s.saveLocked()
}

// ThresholdState returns the last observed side of a threshold, plus the
// value it was at when last notified (0 if never notified) — задача 47's
// "further drop" re-notification needs that last part. The first sample is
// deliberately only a baseline: an alert means a later crossing, not that a
// just-created watch happened to start on the alerting side of its limit.
func (s *Store) ThresholdState(id string) (known, met bool, lastNotifiedValue float64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return false, false, 0, ErrNotFound
	}
	return w.ThresholdKnown, w.ThresholdMet, w.LastNotifiedValue, nil
}

// RecordThresholdState saves an observation that did not produce an alert:
// initial baselining, staying on one side, or resetting after the rate moves
// back over the boundary.
func (s *Store) RecordThresholdState(id string, met bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return ErrNotFound
	}
	w.ThresholdKnown, w.ThresholdMet = true, met
	return s.saveLocked()
}

// RecordThresholdCrossing persists a delivered alert, the new side of its
// threshold, and the value it fired at (for задача 47's further-drop
// re-notification — see Watch.ReNotifyDropFraction). It uses the same daily
// budget accounting as ordinary watcher notifications without putting
// synthetic rate items into Seen.
func (s *Store) RecordThresholdCrossing(id string, met bool, value float64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.disk.Watches[id]
	if !ok {
		return ErrNotFound
	}
	w.ThresholdKnown, w.ThresholdMet = true, met
	w.LastNotifiedValue = value
	w.Hits++
	w.bumpNotified(now)
	return s.saveLocked()
}

// Sweep disables every watch whose auto-expiry has just passed and returns
// them, so the caller can send a one-time "наблюдение истекло" notice.
func (s *Store) Sweep(now time.Time) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	var expired []Watch
	for _, w := range s.disk.Watches {
		if w.Enabled && !w.ExpiresAt.IsZero() && !now.Before(w.ExpiresAt) {
			w.Enabled = false
			expired = append(expired, *w)
		}
	}
	if len(expired) > 0 {
		_ = s.saveLocked()
	}
	return expired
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

func newID() string {
	b := make([]byte, 12)
	_, _ = cryptorand.Read(b)
	return hex.EncodeToString(b)
}
