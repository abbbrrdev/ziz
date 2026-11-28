package livecalls

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/pending"
)

const DecisionWait = 60 * time.Second

var ErrInactiveCall = errors.New("live call is not awaiting this decision")
var sensitiveDigits = regexp.MustCompile(`(?:[0-9][ -]?){11,18}[0-9]`)

type OwnerDecision struct {
	Approved bool
	Args     json.RawMessage
}
type approvalSession struct {
	owner     string
	active    bool
	pendingID string
	deadline  time.Time
	ch        chan OwnerDecision
}

// Approvals tracks the lifecycle of decisions for active calls. The exact
// proposal is held by the encrypted pending store, never by a model response.
// The transport must bind the returned action to a real confirmation card.
type Approvals struct {
	mu       sync.Mutex
	store    *pending.Store
	now      func() time.Time
	sessions map[string]*approvalSession
}

func NewApprovals(store *pending.Store) *Approvals {
	return &Approvals{store: store, now: time.Now, sessions: make(map[string]*approvalSession)}
}
func (a *Approvals) Open(callID, owner string) error {
	if a == nil || a.store == nil || strings.TrimSpace(callID) == "" || strings.TrimSpace(owner) == "" {
		return ErrInactiveCall
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.sessions[callID]; exists {
		return ErrInactiveCall
	}
	a.sessions[callID] = &approvalSession{owner: owner, active: true}
	return nil
}

// Offer stores one exact offer for at most 60 seconds. Earlier pending card
// IDs are returned so the caller can invalidate them in the action store.
func (a *Approvals) Offer(callID, owner string, args json.RawMessage, summary string) (pending.Action, []string, <-chan OwnerDecision, error) {
	if a == nil || len(args) == 0 || !json.Valid(args) || len(args) > 8192 || sensitiveDigits.Match(args) || sensitiveDigits.MatchString(summary) || strings.TrimSpace(summary) == "" || len([]rune(summary)) > 150 {
		return pending.Action{}, nil, nil, ErrInactiveCall
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[callID]
	if s == nil || !s.active || s.owner != owner || s.pendingID != "" || s.ch != nil {
		return pending.Action{}, nil, nil, ErrInactiveCall
	}
	p, old, err := a.store.CreateShort(owner, "live_call_offer", callID, args, summary, DecisionWait)
	if err != nil {
		return pending.Action{}, nil, nil, err
	}
	s.pendingID = p.ID
	s.deadline = p.ExpiresAt
	s.ch = make(chan OwnerDecision, 1)
	return p, old, s.ch, nil
}

// Resolve can be called only after the transport verified a real card tap.
// The runtime must still check call liveness when acting on the returned event.
func (a *Approvals) Resolve(callID, owner, id string, approve bool) error {
	if a == nil {
		return ErrInactiveCall
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[callID]
	if s == nil || !s.active || s.owner != owner || s.pendingID == "" || s.pendingID != id || !a.now().Before(s.deadline) {
		return ErrInactiveCall
	}
	settled, err := a.store.Resolve(id, owner, approve)
	if err != nil {
		return err
	}
	s.pendingID = ""
	s.ch <- OwnerDecision{Approved: approve, Args: append(json.RawMessage(nil), settled.Args...)}
	close(s.ch)
	return nil
}

// Close must be called on hangup, timeout, disconnect and cancellation. It
// prevents future resolutions and rejects the outstanding persisted action.
func (a *Approvals) Close(callID, owner string) error {
	if a == nil {
		return ErrInactiveCall
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[callID]
	if s == nil || s.owner != owner {
		return ErrInactiveCall
	}
	s.active = false
	delete(a.sessions, callID)
	if s.pendingID != "" {
		_, err := a.store.Resolve(s.pendingID, owner, false)
		if s.ch != nil {
			close(s.ch)
		}
		if err != nil && !errors.Is(err, pending.ErrExpired) && !errors.Is(err, pending.ErrSuperseded) {
			return err
		}
	}
	return nil
}

// Wait may run in a separate goroutine while SIP events continue to be
// processed. It closes the call on timeout or cancellation, and never grants
// approval after the deadline. The caller must hang up on a false result.
func (a *Approvals) Wait(ctx context.Context, callID, owner string, ch <-chan OwnerDecision) (OwnerDecision, bool) {
	if a == nil || ch == nil {
		return OwnerDecision{}, false
	}
	a.mu.Lock()
	s := a.sessions[callID]
	if s == nil || !s.active || s.owner != owner || s.ch != ch {
		a.mu.Unlock()
		return OwnerDecision{}, false
	}
	remaining := s.deadline.Sub(a.now())
	a.mu.Unlock()
	if remaining <= 0 {
		_ = a.Close(callID, owner)
		return OwnerDecision{}, false
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case d, ok := <-ch:
		if !ok || ctx.Err() != nil {
			_ = a.Close(callID, owner)
			return OwnerDecision{}, false
		}
		a.mu.Lock()
		current := a.sessions[callID]
		active := current != nil && current.active && current.owner == owner && current.ch == ch
		if active {
			current.ch = nil
		}
		a.mu.Unlock()
		if !active {
			return OwnerDecision{}, false
		}
		return d, true
	case <-ctx.Done():
		_ = a.Close(callID, owner)
		return OwnerDecision{}, false
	case <-timer.C:
		_ = a.Close(callID, owner)
		return OwnerDecision{}, false
	}
}
