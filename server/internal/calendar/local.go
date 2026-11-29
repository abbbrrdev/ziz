package calendar

import (
	"context"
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

// handleCal is one person's slice of the built-in calendar.
type handleCal struct {
	Events   []Event `json:"events,omitempty"`
	ICSToken string  `json:"ics_token,omitempty"`
}

// Store is Ziz's own calendar for people without Google Calendar
// (data/calendar.json, encrypted — events and the ICS subscription token
// are both personal, docs/security-audit-2026-11.md №12).
type Store struct {
	mu   sync.Mutex
	path string
	dir  string
	key  []byte
	s    map[string]*handleCal
}

func OpenStore(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "calendar.json"); err != nil {
		return nil, err
	}
	st := &Store{path: filepath.Join(dir, "calendar.json"), dir: dir, key: append([]byte(nil), key...), s: map[string]*handleCal{}}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(st.path, st.key, "calendar", backupDir, &st.s); err != nil {
		return nil, fmt.Errorf("calendar.json: %w", err)
	}
	return st, nil
}

func (st *Store) save() error {
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		return err
	}
	return crypt.SaveJSON(st.path, st.key, "calendar", st.s)
}

func (st *Store) handleLocked(handle string) *handleCal {
	h, ok := st.s[handle]
	if !ok {
		h = &handleCal{}
		st.s[handle] = h
	}
	return h
}

// List returns handle's events overlapping [from, to), earliest first.
func (st *Store) List(handle string, from, to time.Time) []Event {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Event
	for _, e := range st.handleLocked(handle).Events {
		if e.Start.Before(to) && from.Before(e.End) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Event) int { return a.Start.Compare(b.Start) })
	return out
}

// Get looks up one event by ID.
func (st *Store) Get(handle, id string) (Event, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, e := range st.handleLocked(handle).Events {
		if e.ID == id {
			return e, nil
		}
	}
	return Event{}, fmt.Errorf("%w: %s", ErrEventNotFound, id)
}

// Create adds an event, assigning it an ID.
func (st *Store) Create(handle string, e Event) (Event, error) {
	if !e.Start.Before(e.End) {
		return Event{}, errors.New("event end must be after start")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	e.ID = newID()
	h := st.handleLocked(handle)
	h.Events = append(h.Events, e)
	return e, st.save()
}

// Update replaces an existing event by ID.
func (st *Store) Update(handle string, e Event) (Event, error) {
	if !e.Start.Before(e.End) {
		return Event{}, errors.New("event end must be after start")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	h := st.handleLocked(handle)
	i := slices.IndexFunc(h.Events, func(x Event) bool { return x.ID == e.ID })
	if i < 0 {
		return Event{}, fmt.Errorf("%w: %s", ErrEventNotFound, e.ID)
	}
	h.Events[i] = e
	return e, st.save()
}

// Delete removes an event by ID.
func (st *Store) Delete(handle, id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	h := st.handleLocked(handle)
	i := slices.IndexFunc(h.Events, func(x Event) bool { return x.ID == id })
	if i < 0 {
		return fmt.Errorf("%w: %s", ErrEventNotFound, id)
	}
	before := slices.Clone(h.Events)
	h.Events = slices.Delete(h.Events, i, i+1)
	if err := st.save(); err != nil {
		h.Events = before
		return err
	}
	return nil
}

// Token returns handle's ICS subscription token, generating one the first time.
func (st *Store) Token(handle string) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	h := st.handleLocked(handle)
	if h.ICSToken != "" {
		return h.ICSToken, nil
	}
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	h.ICSToken = tok
	return tok, st.save()
}

// HandleForToken resolves an ICS subscription URL's token back to a handle.
func (st *Store) HandleForToken(token string) (string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for handle, h := range st.s {
		if h.ICSToken == token {
			return handle, true
		}
	}
	return "", false
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "e" + hex.EncodeToString(b)
}

// newToken is long and random — the ICS endpoint has no other auth, anyone
// with the URL can read the feed, same trust model as any calendar
// subscription link. 16 bytes (128 bits) keeps the resulting /cal/<token>.ics
// link shorter — same strength as a random UUID, still cryptographically
// infeasible to guess — while 32 would make the link needlessly long for a
// person (or a model relaying it) to handle.
func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// localProvider adapts Store to Provider for one handle.
type localProvider struct {
	store  *Store
	handle string
}

func (p localProvider) List(_ context.Context, from, to time.Time) ([]Event, error) {
	return p.store.List(p.handle, from, to), nil
}

func (p localProvider) FreeBusy(_ context.Context, from, to time.Time) ([]Range, error) {
	return busyFromEvents(p.store.List(p.handle, from, to)), nil
}

func (p localProvider) Get(_ context.Context, id string) (Event, error) {
	return p.store.Get(p.handle, id)
}

func (p localProvider) Create(_ context.Context, e Event) (Event, error) {
	return p.store.Create(p.handle, e)
}
func (p localProvider) Update(_ context.Context, e Event) (Event, error) {
	return p.store.Update(p.handle, e)
}
func (p localProvider) Delete(_ context.Context, id string) error {
	return p.store.Delete(p.handle, id)
}
