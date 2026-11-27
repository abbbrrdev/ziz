// Package business keeps the short-lived private state Telegram Business
// needs. It is deliberately separate from the regular user store: messages
// from somebody else's personal chat must never become Ziz memory.
package business

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const (
	StatusPending = "pending"
	StatusSending = "sending"
	StatusSent    = "sent"
	StatusSkipped = "skipped"
)

// Connection is the minimum durable record Telegram sends in a
// business_connection update. UserChatID is where Ziz sends the owner the
// summary; it may differ from UserID in future Bot API versions.
type Connection struct {
	ID         string    `json:"id"`
	UserID     int64     `json:"user_id"`
	UserChatID int64     `json:"user_chat_id"`
	CanReply   bool      `json:"can_reply"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"created_at"`
}

// Message is only the small text window needed to make a reply draft. It is
// removed with the rest of a conversation after the configured TTL.
type Message struct {
	ID           int64     `json:"id"`
	ConnectionID string    `json:"connection_id"`
	ChatID       int64     `json:"chat_id"`
	SenderID     int64     `json:"sender_id"`
	SenderName   string    `json:"sender_name,omitempty"`
	Text         string    `json:"text"`
	Outgoing     bool      `json:"outgoing"`
	At           time.Time `json:"at"`
}

// Draft stays private until its owner explicitly sends it. It is not copied
// to state.json or a normal agent conversation.
type Draft struct {
	ID           string    `json:"id"`
	OwnerID      int64     `json:"owner_id"`
	ConnectionID string    `json:"connection_id"`
	ChatID       int64     `json:"chat_id"`
	PeerName     string    `json:"peer_name,omitempty"`
	Text         string    `json:"text"`
	CanReply     bool      `json:"can_reply"`
	Status       string    `json:"status"`
	Presented    bool      `json:"presented,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type exclusion struct {
	OwnerID int64  `json:"owner_id"`
	ChatID  int64  `json:"chat_id"`
	Name    string `json:"name,omitempty"`
}

type away struct {
	OwnerID int64     `json:"owner_id"`
	Until   time.Time `json:"until"`
	DraftID string    `json:"draft_id,omitempty"`
}

type disk struct {
	Connections []Connection `json:"connections"`
	Messages    []Message    `json:"messages,omitempty"`
	Drafts      []Draft      `json:"drafts,omitempty"`
	Exclusions  []exclusion  `json:"exclusions,omitempty"`
	Away        []away       `json:"away,omitempty"`
}

type encryptedDisk struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}

// Store writes data/business.json atomically. Its methods return copies, so
// callers cannot accidentally retain or log another person's message text.
type Store struct {
	mu   sync.Mutex
	path string
	ttl  time.Duration
	key  []byte
	now  func() time.Time
	disk disk
}

// Open decrypts data/business.json with the server's AES-GCM key. Business
// messages and drafts are sensitive third-party content, so this package
// refuses to run at all without the 32-byte ZIZ_SECRET_KEY.
func Open(dir string, ttlDays int, key []byte) (*Store, error) {
	if ttlDays < 1 {
		return nil, errors.New("business TTL must be at least one day")
	}
	if len(key) != 32 {
		return nil, errors.New("telegram business needs ZIZ_SECRET_KEY (32 bytes base64) to encrypt data/business.json")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "business.json"), ttl: time.Duration(ttlDays) * 24 * time.Hour, key: append([]byte(nil), key...), now: time.Now}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	var encrypted encryptedDisk
	if err := json.Unmarshal(b, &encrypted); err != nil {
		return nil, fmt.Errorf("parse encrypted business.json: %w", err)
	}
	if encrypted.Version != 1 || encrypted.Ciphertext == "" {
		return nil, errors.New("business.json is not encrypted; remove it before enabling Telegram Business")
	}
	plain, err := crypt.DecryptContext(s.key, "business", encrypted.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("decrypt business.json: %w", err)
	}
	if err := json.Unmarshal(plain, &s.disk); err != nil {
		return nil, fmt.Errorf("parse business.json: %w", err)
	}
	if s.cleanupLocked() {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) UpsertConnection(c Connection) error {
	if strings.TrimSpace(c.ID) == "" || c.UserID == 0 {
		return errors.New("business connection needs id and user")
	}
	if c.UserChatID == 0 {
		c.UserChatID = c.UserID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Connections {
		if s.disk.Connections[i].ID == c.ID {
			if c.CreatedAt.IsZero() {
				c.CreatedAt = s.disk.Connections[i].CreatedAt
			}
			s.disk.Connections[i] = c
			return s.saveLocked()
		}
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = s.now()
	}
	s.disk.Connections = append(s.disk.Connections, c)
	return s.saveLocked()
}

func (s *Store) Connection(id string) (Connection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.disk.Connections {
		if c.ID == id {
			return c, true
		}
	}
	return Connection{}, false
}

// OwnerChat returns the private bot chat where a connection owner receives
// draft summaries. Disabled connections are deliberately ignored.
func (s *Store) OwnerChat(ownerID int64) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Connections) - 1; i >= 0; i-- {
		c := s.disk.Connections[i]
		if c.UserID == ownerID && c.Enabled && c.UserChatID != 0 {
			return c.UserChatID, true
		}
	}
	return 0, false
}

// PutMessage creates or replaces a message by Telegram id. The returned
// history is capped by the caller, never persisted in the regular store.
func (s *Store) PutMessage(m Message) error {
	if m.ConnectionID == "" || m.ChatID == 0 || m.ID == 0 {
		return errors.New("business message needs connection, chat and id")
	}
	m.Text = strings.TrimSpace(m.Text)
	if m.At.IsZero() {
		m.At = s.now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Messages {
		old := &s.disk.Messages[i]
		if old.ConnectionID == m.ConnectionID && old.ChatID == m.ChatID && old.ID == m.ID {
			*old = m
			return s.saveLocked()
		}
	}
	s.disk.Messages = append(s.disk.Messages, m)
	return s.saveLocked()
}

func (s *Store) DeleteMessages(connectionID string, chatID int64, ids []int64) error {
	if connectionID == "" || chatID == 0 || len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.Messages)
	s.disk.Messages = slices.DeleteFunc(s.disk.Messages, func(m Message) bool {
		return m.ConnectionID == connectionID && m.ChatID == chatID && slices.Contains(ids, m.ID)
	})
	if len(s.disk.Messages) == before {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) History(connectionID string, chatID int64, limit int) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Message
	for _, m := range s.disk.Messages {
		if m.ConnectionID == connectionID && m.ChatID == chatID {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b Message) int { return a.At.Compare(b.At) })
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return slices.Clone(out)
}

func (s *Store) Excluded(ownerID, chatID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.disk.Exclusions, func(e exclusion) bool { return e.OwnerID == ownerID && e.ChatID == chatID })
}

// ExcludeByName selects a recent personal conversation by its displayed name.
func (s *Store) ExcludeByName(ownerID int64, query string) (string, bool, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return "", false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var chosen *Message
	for i := range s.disk.Messages {
		m := &s.disk.Messages[i]
		if c, ok := s.connectionLocked(m.ConnectionID); !ok || c.UserID != ownerID || !strings.Contains(strings.ToLower(m.SenderName), query) {
			continue
		}
		if chosen == nil || chosen.At.Before(m.At) {
			chosen = m
		}
	}
	if chosen == nil {
		return "", false, nil
	}
	for _, e := range s.disk.Exclusions {
		if e.OwnerID == ownerID && e.ChatID == chosen.ChatID {
			return e.Name, true, nil
		}
	}
	s.disk.Exclusions = append(s.disk.Exclusions, exclusion{OwnerID: ownerID, ChatID: chosen.ChatID, Name: chosen.SenderName})
	return chosen.SenderName, true, s.saveLocked()
}

func (s *Store) Cleanup() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cleanupLocked() {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) cleanupLocked() bool {
	cutoff := s.now().Add(-s.ttl)
	changed := false
	for _, list := range []any{&s.disk.Messages, &s.disk.Drafts} {
		switch v := list.(type) {
		case *[]Message:
			before := len(*v)
			*v = slices.DeleteFunc(*v, func(m Message) bool { return m.At.Before(cutoff) })
			changed = changed || before != len(*v)
		case *[]Draft:
			before := len(*v)
			*v = slices.DeleteFunc(*v, func(d Draft) bool { return d.CreatedAt.Before(cutoff) })
			changed = changed || before != len(*v)
		}
	}
	return changed
}

func (s *Store) connectionLocked(id string) (Connection, bool) {
	for _, c := range s.disk.Connections {
		if c.ID == id {
			return c, true
		}
	}
	return Connection{}, false
}

func (s *Store) saveLocked() error {
	plain, err := json.Marshal(s.disk)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.EncryptContext(s.key, "business", plain)
	if err != nil {
		return fmt.Errorf("encrypt business.json: %w", err)
	}
	b, err := json.MarshalIndent(encryptedDisk{Version: 1, Ciphertext: ciphertext}, "", "  ")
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
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("d%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
