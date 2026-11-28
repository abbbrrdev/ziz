// Package pending is the server-owned gate for external actions
// (docs/security-audit-2026-11.md #9): email_send_draft, contact_business,
// business_reply, request_quotes, call_business, hold_for_me,
// calendar_delete_event, order_flowers with a chosen florist, my_data
// delete_all, browser booking confirmation and the like. When the model
// calls one of these tools, the server records exactly what it asked for
// here instead of doing it, and only internal/app's confirmation-card
// resolution (a real button tap, a literal "да"/"нет" reply to that card, or
// a mobile tap — never model text, never forwarded/email/website content)
// can ever cause the matching internal/agent tool to actually run, exactly
// once.
package pending

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"crypto/rand"
	"encoding/base64"

	"github.com/rauan/ziz/internal/crypt"
)

var (
	ErrNotFound   = errors.New("pending action not found")
	ErrExpired    = errors.New("pending action expired")
	ErrForbidden  = errors.New("pending action belongs to another owner")
	ErrResolved   = errors.New("pending action was already resolved")
	ErrSuperseded = errors.New("pending action was replaced by a newer one")
)

// TTL is how long a pending action stays confirmable — long enough for a
// person to notice and tap, short enough that a stale card (and whatever
// prompted it) can't be resurrected hours later.
const TTL = 30 * time.Minute

// Decision records how a pending action was settled. Zero value means still
// waiting.
type Decision string

const (
	DecisionApproved   Decision = "approved"
	DecisionRejected   Decision = "rejected"
	DecisionSuperseded Decision = "superseded"
)

// Action is one external action the model asked for, held back until a
// verified "Да" tap. Args is the exact JSON the model's tool call carried —
// re-run verbatim on approval, never re-interpreted from the model's later
// words. Summary is built by the tool's own code from Args (see
// internal/agent's confirmSummary convention), never by the model — it is
// the only thing the confirmation card shows.
type Action struct {
	ID        string          `json:"id"`
	Owner     string          `json:"owner"` // tc.handle: a person, or a group's durable conversation id
	Kind      string          `json:"kind"`  // the gated tool's name
	Args      json.RawMessage `json:"args"`
	Summary   string          `json:"summary"`
	TaskID    string          `json:"task_id,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Decision  Decision        `json:"decision,omitempty"`
	// BatchID is internal/action's confirmation-card batch id, set once the
	// card is actually shown (BindBatch) — internal/app's resolution path
	// looks a tapped action.Action's BatchID up here to find this record.
	BatchID string `json:"batch_id,omitempty"`
}

func (a Action) active(now time.Time) bool { return a.Decision == "" && now.Before(a.ExpiresAt) }

type disk struct {
	Actions map[string]Action `json:"actions"`
}

// Store persists to data/pending_actions.json, encrypted — Args carries the
// exact recipient/text/amount of an external action awaiting confirmation
// (docs/security-audit-2026-11.md №12).
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	disk disk
	now  func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "pending_actions.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "pending_actions.json"), key: append([]byte(nil), key...), now: time.Now, disk: disk{Actions: map[string]Action{}}}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "pending", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("pending_actions.json: %w", err)
	}
	if s.disk.Actions == nil {
		s.disk.Actions = map[string]Action{}
	}
	return s, nil
}

// Create records a new pending action for owner+kind. Any earlier active
// (undecided, unexpired) action for the same owner+kind is marked
// superseded first — rule: changing the arguments (a new business, a new
// text, a new time) burns the old card instead of letting it still resolve
// to the old arguments. supersededBatchIDs names the old action(s)' own
// confirmation-card batch (internal/action), if one was ever bound via
// BindBatch — the caller (internal/app) still has to disable that card
// itself (action.Store.Cancel) so a stale tap on it reports expired
// instead of silently doing nothing.
func (s *Store) Create(owner, kind, taskID string, args json.RawMessage, summary string) (newAction Action, supersededBatchIDs []string, err error) {
	return s.create(owner, kind, taskID, args, summary, TTL)
}

// CreateShort records a confirmation with an explicit lifetime no longer than
// the standard TTL. It is used only by server-owned short-lived workflows.
func (s *Store) CreateShort(owner, kind, taskID string, args json.RawMessage, summary string, ttl time.Duration) (Action, []string, error) {
	if ttl <= 0 || ttl > TTL {
		return Action{}, nil, errors.New("invalid pending action lifetime")
	}
	return s.create(owner, kind, taskID, args, summary, ttl)
}

func (s *Store) create(owner, kind, taskID string, args json.RawMessage, summary string, ttl time.Duration) (newAction Action, supersededBatchIDs []string, err error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(kind) == "" || strings.TrimSpace(summary) == "" {
		return Action{}, nil, errors.New("pending action needs owner, kind and summary")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	for id, existing := range s.disk.Actions {
		if existing.Owner == owner && existing.Kind == kind && existing.active(now) {
			existing.Decision = DecisionSuperseded
			s.disk.Actions[id] = existing
			if existing.BatchID != "" {
				supersededBatchIDs = append(supersededBatchIDs, existing.BatchID)
			}
		}
	}
	a := Action{
		ID: newID(), Owner: owner, Kind: kind, Args: append(json.RawMessage(nil), args...),
		Summary: summary, TaskID: taskID, CreatedAt: now, ExpiresAt: now.Add(ttl),
	}
	s.disk.Actions[a.ID] = a
	if err := s.saveLocked(); err != nil {
		return Action{}, nil, err
	}
	return a, supersededBatchIDs, nil
}

// BindBatch records which internal/action confirmation-card batch resolves
// this pending action, once that card has actually been sent.
func (s *Store) BindBatch(id, batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.disk.Actions[id]
	if !ok {
		return ErrNotFound
	}
	a.BatchID = batchID
	s.disk.Actions[id] = a
	return s.saveLocked()
}

// FindByBatch looks up the pending action a confirmation-card batch belongs
// to — internal/app's resolution path calls this after internal/action has
// already verified the tap/reply's owner, group and author scope against
// that exact batch; FindByBatch itself does not re-check ownership.
func (s *Store) FindByBatch(batchID string) (Action, bool) {
	if batchID == "" {
		return Action{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.disk.Actions {
		if a.BatchID == batchID {
			return a, true
		}
	}
	return Action{}, false
}

// Resolve atomically settles a pending action as approved or rejected and
// returns the settled copy (Args/Summary as originally proposed). It is
// safe to call concurrently and exactly one caller ever observes a nil
// error for a given id — every other resolution attempt (replay, a second
// tap, a stale superseded card) gets a distinct error instead of silently
// repeating the first result.
func (s *Store) Resolve(id, owner string, approve bool) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	a, ok := s.disk.Actions[id]
	if !ok {
		return Action{}, ErrNotFound
	}
	if a.Owner != owner {
		return Action{}, ErrForbidden
	}
	if a.Decision == DecisionSuperseded {
		return Action{}, ErrSuperseded
	}
	if a.Decision != "" {
		return Action{}, ErrResolved
	}
	if !now.Before(a.ExpiresAt) {
		return Action{}, ErrExpired
	}
	settled := a
	if approve {
		settled.Decision = DecisionApproved
	} else {
		settled.Decision = DecisionRejected
	}
	s.disk.Actions[id] = settled
	if err := s.saveLocked(); err != nil {
		return Action{}, err
	}
	return settled, nil
}

// Get returns a read-only copy, mainly for logging/diagnostics.
func (s *Store) Get(id string) (Action, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.disk.Actions[id]
	return a, ok
}

func (s *Store) pruneLocked(now time.Time) {
	for id, a := range s.disk.Actions {
		// Keep a decided action a little past its own expiry so a slightly
		// delayed duplicate resolution attempt still gets ErrResolved/
		// ErrSuperseded instead of ErrNotFound — but don't keep it forever.
		if now.Sub(a.ExpiresAt) > TTL {
			delete(s.disk.Actions, id)
		}
	}
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "pending", s.disk)
}

func newID() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err == nil {
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return fmt.Sprintf("p%x", time.Now().UnixNano())
}
