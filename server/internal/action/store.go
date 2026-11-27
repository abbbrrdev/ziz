// Package action stores short-lived, opaque message actions. The action id
// placed in a Telegram callback or mapped from a WhatsApp poll never contains
// user text or a URL, so the messenger cannot forge an instruction for Ziz.
package action

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	ErrNotFound  = errors.New("action not found")
	ErrExpired   = errors.New("action expired")
	ErrForbidden = errors.New("action belongs to another person")
)

const defaultTTL = 24 * time.Hour

// Action is persisted in data/actions.json. Owner is the personal chat or
// group that owns the list. Group and Author are populated for a group card
// so one participant cannot choose on another participant's behalf.
type Action struct {
	ID      string    `json:"id"`
	Owner   string    `json:"owner"`
	Group   string    `json:"group,omitempty"`
	Author  string    `json:"author,omitempty"`
	Payload string    `json:"payload"`
	Expires time.Time `json:"expires"`
	BatchID string    `json:"batch_id,omitempty"`
}

type Batch struct {
	ID       string    `json:"id"`
	Owner    string    `json:"owner"`
	Group    string    `json:"group,omitempty"`
	Author   string    `json:"author,omitempty"`
	Actions  []string  `json:"actions"`
	NativeID string    `json:"native_id,omitempty"`
	Labels   []string  `json:"labels,omitempty"`
	Expires  time.Time `json:"expires"`
	// Kind and Title describe the card regardless of how it was delivered
	// (button, widget, poll, numbered text): Kind is "options" or "confirm"
	// (see internal/app's confirmShape), Title is the card's title — used to
	// build the "[Нажал «Да» в карточке «<title>»]" note a resolved confirm
	// action is wrapped in before it reaches the agent.
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title,omitempty"`
	// WidgetChatID/WidgetMessageID identify the Telegram Widget message this
	// batch belongs to (task 14), so a widget_query can be rejected unless it
	// really came from that exact message, not just a guessed/stale id.
	WidgetChatID    int64 `json:"widget_chat_id,omitempty"`
	WidgetMessageID int64 `json:"widget_message_id,omitempty"`
	// WidgetData is the exact chat_data last sent/edited for this widget —
	// editMessageWidgetData replaces chat_data wholesale, so updating one
	// field (e.g. marking a choice) needs the full previous payload back.
	WidgetData string `json:"widget_data,omitempty"`
	// Signature identifies "the same card" (see Signature) for RecentUnanswered's
	// dedup check — a model re-asking show_options every reply must not
	// resend an identical, still-unanswered card.
	Signature string `json:"signature,omitempty"`
	// AnsweredAt is set the moment any action in this batch is resolved
	// (Resolve/ResolveNumber/ResolveNativePoll/ResolveWidget); zero means
	// still waiting on a choice.
	AnsweredAt time.Time `json:"answered_at,omitempty"`
}

// Signature identifies "the same card" for the dedup check in
// RecentUnanswered: the card's title plus its options' visible labels, in
// order. Two show_options calls with the same title and labels are the same
// card to the person even if the model's internal choice text differs.
func Signature(title string, labels []string) string {
	h := sha256.New()
	h.Write([]byte(title))
	for _, l := range labels {
		h.Write([]byte{0})
		h.Write([]byte(l))
	}
	return hex.EncodeToString(h.Sum(nil))
}

type disk struct {
	Actions map[string]Action `json:"actions"`
	Batches map[string]Batch  `json:"batches,omitempty"`
}

// Store writes data/actions.json encrypted — a batch's Payload can carry
// message text the model composed for a confirmation card
// (docs/security-audit-2026-11.md №12).
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	disk disk
	now  func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "actions.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "actions.json"), key: append([]byte(nil), key...), now: time.Now, disk: disk{Actions: map[string]Action{}, Batches: map[string]Batch{}}}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "action", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("actions.json: %w", err)
	}
	if s.disk.Actions == nil {
		s.disk.Actions = map[string]Action{}
	}
	if s.disk.Batches == nil {
		s.disk.Batches = map[string]Batch{}
	}
	return s, nil
}

// CreateBatch creates a selection action for every payload. Labels are the
// short visible poll/button labels and must have the same order as payloads.
// signature is the dedup key from Signature (pass "" to opt out — never
// treated as a duplicate of anything); kind is "options" or "confirm" and
// title is the card's title, both kept for resolvedMessage-style callers.
func (s *Store) CreateBatch(owner, group, author, signature, kind, title string, labels, payloads []string) (Batch, []Action, error) {
	if strings.TrimSpace(owner) == "" || len(payloads) < 1 || len(payloads) != len(labels) {
		return Batch{}, nil, errors.New("action batch needs owner and matching labels/payloads")
	}
	now := s.now()
	expires := now.Add(defaultTTL)
	b := Batch{ID: newID(), Owner: owner, Group: group, Author: author, Signature: signature, Kind: kind, Title: title, Labels: append([]string(nil), labels...), Expires: expires}
	actions := make([]Action, len(payloads))
	for i, payload := range payloads {
		actions[i] = Action{ID: newID(), Owner: owner, Group: group, Author: author, Payload: payload, Expires: expires, BatchID: b.ID}
		b.Actions = append(b.Actions, actions[i].ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	for _, a := range actions {
		s.disk.Actions[a.ID] = a
	}
	s.disk.Batches[b.ID] = b
	if err := s.saveLocked(); err != nil {
		return Batch{}, nil, err
	}
	return b, actions, nil
}

// RecentUnanswered finds an unanswered, unexpired batch for this scope with
// the same signature created within `within` of now — used to avoid
// resending an identical card while the person hasn't responded yet.
func (s *Store) RecentUnanswered(owner, group, author, signature string, within time.Duration, now time.Time) (Batch, bool) {
	if signature == "" {
		return Batch{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.disk.Batches {
		if b.Signature != signature || !b.AnsweredAt.IsZero() {
			continue
		}
		if b.Owner != owner || b.Group != group || (b.Author != "" && b.Author != author) {
			continue
		}
		if !now.Before(b.Expires) {
			continue
		}
		created := b.Expires.Add(-defaultTTL)
		if now.Sub(created) > within {
			continue
		}
		return b, true
	}
	return Batch{}, false
}

// markAnsweredLocked records that batchID got a response, so
// RecentUnanswered stops treating it as a live duplicate. Called from every
// successful Resolve* path; best-effort — a save failure here must not fail
// the resolve itself (the choice was already valid).
func (s *Store) markAnsweredLocked(batchID string, now time.Time) {
	b, ok := s.disk.Batches[batchID]
	if !ok || !b.AnsweredAt.IsZero() {
		return
	}
	b.AnsweredAt = now
	s.disk.Batches[batchID] = b
	_ = s.saveLocked()
}

// Batch returns a copy of a stored batch, mainly so a widget_query handler
// can read Kind/WidgetData to build the next chat_data (see internal/app).
func (s *Store) Batch(id string) (Batch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.disk.Batches[id]
	return b, ok
}

// UpdateWidgetData overwrites the batch's remembered chat_data after a
// successful editMessageWidgetData call, so the next tap still has the full
// payload to merge its own change into.
func (s *Store) UpdateWidgetData(batchID, data string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.disk.Batches[batchID]
	if !ok {
		return ErrNotFound
	}
	b.WidgetData = data
	s.disk.Batches[batchID] = b
	return s.saveLocked()
}

// BindNativePoll records the opaque WhatsApp poll id after delivery.
func (s *Store) BindNativePoll(batchID, nativeID string) error {
	if nativeID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.disk.Batches[batchID]
	if !ok {
		return ErrNotFound
	}
	b.NativeID = nativeID
	s.disk.Batches[batchID] = b
	return s.saveLocked()
}

// Resolve validates callback scope and returns its stored agent prompt.
func (s *Store) Resolve(id, owner, group, author string) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	a, ok := s.disk.Actions[id]
	if !ok {
		return Action{}, ErrNotFound
	}
	if !now.Before(a.Expires) {
		s.pruneLocked(now)
		_ = s.saveLocked()
		return Action{}, ErrExpired
	}
	if a.Owner != owner || a.Group != group || (a.Author != "" && a.Author != author) {
		return Action{}, ErrForbidden
	}
	if b, ok := s.disk.Batches[a.BatchID]; ok && strings.HasPrefix(b.Kind, "button") && !b.AnsweredAt.IsZero() {
		return Action{}, ErrExpired
	}
	s.markAnsweredLocked(a.BatchID, now)
	return a, nil
}

// BindWidget records which exact Telegram message a batch's Widget was sent
// as, plus its current chat_data, so ResolveWidget can reject a widget_query
// that doesn't come from that message (a stale or guessed action id for the
// right owner isn't enough) and a later tap can rebuild the next chat_data
// from the last one. Kind was already set by CreateBatch.
func (s *Store) BindWidget(batchID string, chatID, messageID int64, data string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.disk.Batches[batchID]
	if !ok {
		return ErrNotFound
	}
	b.WidgetChatID, b.WidgetMessageID, b.WidgetData = chatID, messageID, data
	s.disk.Batches[b.ID] = b
	return s.saveLocked()
}

// ResolveWidget is Resolve for a Telegram Widget tap (task 14): Telegram
// Widgets are production-ready only in a private chat, so there is no group
// or author to check — only that id's owner matches, it hasn't expired, and
// it was issued for exactly this chat+message (BindWidget).
func (s *Store) ResolveWidget(id, owner string, chatID, messageID int64) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	a, ok := s.disk.Actions[id]
	if !ok {
		return Action{}, ErrNotFound
	}
	if !now.Before(a.Expires) {
		s.pruneLocked(now)
		_ = s.saveLocked()
		return Action{}, ErrExpired
	}
	if a.Owner != owner {
		return Action{}, ErrForbidden
	}
	b, ok := s.disk.Batches[a.BatchID]
	if !ok || b.WidgetChatID != chatID || b.WidgetMessageID != messageID {
		return Action{}, ErrForbidden
	}
	s.markAnsweredLocked(a.BatchID, now)
	return a, nil
}

// ResolveNumber maps a clean "1"–"8" reply to the most recent active list
// for the same scope. It lets text-only channels use the same action data.
func (s *Store) ResolveNumber(owner, group, author, value string) (Action, error) {
	value = strings.TrimSpace(value)
	if len(value) != 1 || value[0] < '1' || value[0] > '8' {
		return Action{}, ErrNotFound
	}
	index := int(value[0] - '1')
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var newest Batch
	for _, b := range s.disk.Batches {
		if b.Owner == owner && b.Group == group && (b.Author == "" || b.Author == author) && now.Before(b.Expires) && len(b.Actions) > index && (!strings.HasPrefix(b.Kind, "button") || b.AnsweredAt.IsZero()) && (newest.Expires.IsZero() || b.Expires.After(newest.Expires)) {
			newest = b
		}
	}
	if newest.ID == "" {
		return Action{}, ErrNotFound
	}
	return s.resolveLocked(newest.Actions[index], owner, group, author, now)
}

// ResolveNativePoll maps WhatsApp's SHA-256 option hash to its action. The
// input comes from whatsmeow's decryption, not from normal message text.
func (s *Store) ResolveNativePoll(nativeID, owner, group, author string, hashes [][]byte) ([]Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var b Batch
	for _, candidate := range s.disk.Batches {
		if candidate.NativeID == nativeID {
			b = candidate
			break
		}
	}
	if b.ID == "" {
		return nil, ErrNotFound
	}
	if !now.Before(b.Expires) {
		s.pruneLocked(now)
		_ = s.saveLocked()
		return nil, ErrExpired
	}
	if b.Owner != owner || b.Group != group || (b.Author != "" && b.Author != author) {
		return nil, ErrForbidden
	}
	var out []Action
	for _, selected := range hashes {
		for i, label := range b.Labels {
			h := sha256.Sum256([]byte(label))
			if string(h[:]) != string(selected) {
				continue
			}
			a, err := s.resolveLocked(b.Actions[i], owner, group, author, now)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
			break
		}
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

func (s *Store) resolveLocked(id, owner, group, author string, now time.Time) (Action, error) {
	a, ok := s.disk.Actions[id]
	if !ok {
		return Action{}, ErrNotFound
	}
	if !now.Before(a.Expires) {
		return Action{}, ErrExpired
	}
	if a.Owner != owner || a.Group != group || (a.Author != "" && a.Author != author) {
		return Action{}, ErrForbidden
	}
	if b, ok := s.disk.Batches[a.BatchID]; ok && strings.HasPrefix(b.Kind, "button") && !b.AnsweredAt.IsZero() {
		return Action{}, ErrExpired
	}
	s.markAnsweredLocked(a.BatchID, now)
	return a, nil
}

func (s *Store) pruneLocked(now time.Time) {
	for id, a := range s.disk.Actions {
		if !now.Before(a.Expires) {
			delete(s.disk.Actions, id)
		}
	}
	for id, b := range s.disk.Batches {
		if !now.Before(b.Expires) {
			delete(s.disk.Batches, id)
		}
	}
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "action", s.disk)
}

func newID() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err == nil {
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return fmt.Sprintf("a%x", time.Now().UnixNano())
}
