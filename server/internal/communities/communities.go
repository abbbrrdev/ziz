// Package communities holds the minimal durable record behind задача 53
// ("сообщества по интересам"): a public or private catalog entry wrapping an
// existing Telegram group — topic, city, description, rules, owner and
// invite link. It is a plain, independently testable leaf: it knows nothing
// about Telegram, the agent or internal/memory. Recommendations (Find) use
// only the explicit topic+city a person asked for — nothing is read from any
// personal-memory store.
package communities

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/crypt"
)

var (
	ErrNotFound     = errors.New("community not found")
	ErrOwner        = errors.New("community belongs to another person")
	ErrUnknownTopic = errors.New("тема не из списка доступных")
)

// Community wraps one existing Telegram group as a catalog entry.
// OwnerHandle is the stable personal chat handle of whoever registered it
// (the author of the message inside the group, never a display name).
// GroupID is the group's own durable handle (tgg:…) — see
// docs/architecture/group.md. InviteLink is only ever set from a real
// Telegram Bot API result or a link the owner pasted themselves; Store never
// invents one.
type Community struct {
	ID          string    `json:"id"`
	Topic       string    `json:"topic"`
	City        string    `json:"city"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Rules       string    `json:"rules,omitempty"`
	OwnerHandle string    `json:"owner_handle"`
	GroupID     string    `json:"group_id"`
	InviteLink  string    `json:"invite_link,omitempty"`
	Public      bool      `json:"public"`
	ReportedBy  []string  `json:"reported_by,omitempty"`
	Hidden      bool      `json:"hidden,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type disk struct {
	Communities []Community `json:"communities"`
}

// Store writes data/communities.json atomically, following the same
// temp+rename+mutex pattern as internal/sites, internal/group and
// internal/boardgames. topics is the fixed, lower-cased allow-list a
// Community's Topic must match (ZIZ_COMMUNITY_TOPICS); reportThreshold is
// how many distinct complainants hide an entry from Find.
type Store struct {
	mu              sync.Mutex
	path            string
	key             []byte
	disk            disk
	now             func() time.Time
	topics          []string
	reportThreshold int
}

func Open(dir string, key []byte, topics []string, reportThreshold int) (*Store, error) {
	if err := crypt.RequireKey(key, "communities.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	clean := make([]string, 0, len(topics))
	for _, t := range topics {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			clean = append(clean, t)
		}
	}
	if reportThreshold < 1 {
		reportThreshold = 1
	}
	s := &Store{path: filepath.Join(dir, "communities.json"), key: append([]byte(nil), key...), now: time.Now, topics: clean, reportThreshold: reportThreshold}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "communities", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("communities.json: %w", err)
	}
	return s, nil
}

// Topics lists the allowed topics, for the agent tool schema's enum.
func (s *Store) Topics() []string { return append([]string(nil), s.topics...) }

func (s *Store) validTopic(topic string) (string, bool) {
	topic = strings.ToLower(strings.TrimSpace(topic))
	for _, t := range s.topics {
		if t == topic {
			return topic, true
		}
	}
	return "", false
}

// Create registers groupID as a community, or updates the existing entry for
// that same group (re-registering, e.g. after changing the description) —
// one Telegram group is always exactly one community. owner must match the
// original owner on an update.
func (s *Store) Create(owner, groupID, topic, city, title, description, rules string, public bool) (Community, error) {
	if owner == "" || groupID == "" {
		return Community{}, errors.New("нужна существующая группа и её владелец")
	}
	topic, ok := s.validTopic(topic)
	if !ok {
		return Community{}, ErrUnknownTopic
	}
	city = strings.TrimSpace(city)
	title = strings.TrimSpace(title)
	if city == "" || title == "" {
		return Community{}, errors.New("нужны город и название сообщества")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if i := s.byGroupLocked(groupID); i >= 0 {
		if s.disk.Communities[i].OwnerHandle != owner {
			return Community{}, ErrOwner
		}
		c := &s.disk.Communities[i]
		c.Topic, c.City, c.Title = topic, city, clip(title, 120)
		c.Description, c.Rules, c.Public = clip(strings.TrimSpace(description), 600), clip(strings.TrimSpace(rules), 600), public
		c.UpdatedAt = now
		if err := s.saveLocked(); err != nil {
			return Community{}, err
		}
		return *c, nil
	}
	id, err := randomID()
	if err != nil {
		return Community{}, err
	}
	c := Community{
		ID: id, Topic: topic, City: city, Title: clip(title, 120),
		Description: clip(strings.TrimSpace(description), 600), Rules: clip(strings.TrimSpace(rules), 600),
		OwnerHandle: owner, GroupID: groupID, Public: public, CreatedAt: now, UpdatedAt: now,
	}
	s.disk.Communities = append(s.disk.Communities, c)
	if err := s.saveLocked(); err != nil {
		return Community{}, err
	}
	return c, nil
}

// AttachInviteLink records a real invite link — either the result of a
// successful Bot API createChatInviteLink call, or one the owner pasted
// themselves. Store never invents a link on its own.
func (s *Store) AttachInviteLink(groupID, link string) (Community, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.byGroupLocked(groupID)
	if i < 0 {
		return Community{}, ErrNotFound
	}
	s.disk.Communities[i].InviteLink = strings.TrimSpace(link)
	s.disk.Communities[i].UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return Community{}, err
	}
	return s.disk.Communities[i], nil
}

func (s *Store) ByGroup(groupID string) (Community, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.byGroupLocked(groupID)
	if i < 0 {
		return Community{}, false
	}
	return s.disk.Communities[i], true
}

// Find returns public, non-hidden communities matching topic and city
// (case-insensitive exact match on both) — the only inputs are what the
// person explicitly asked for; nothing here consults personal memory.
func (s *Store) Find(topic, city string) []Community {
	topic = strings.ToLower(strings.TrimSpace(topic))
	city = strings.ToLower(strings.TrimSpace(city))
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Community
	for _, c := range s.disk.Communities {
		if !c.Public || c.Hidden {
			continue
		}
		if topic != "" && strings.ToLower(c.Topic) != topic {
			continue
		}
		if city != "" && strings.ToLower(c.City) != city {
			continue
		}
		out = append(out, c)
	}
	return out
}

// Report records one more complaint against a community. Repeating from the
// same complainant does not grow the count. Hidden flips to true once
// distinct complainants reach reportThreshold — the record itself is never
// deleted, only excluded from Find until an operator reviews it.
func (s *Store) Report(id, complainant string) (Community, error) {
	complainant = strings.ToLower(strings.TrimSpace(complainant))
	if complainant == "" {
		return Community{}, errors.New("жалобщик не определён")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.byIDLocked(id)
	if i < 0 {
		return Community{}, ErrNotFound
	}
	c := &s.disk.Communities[i]
	for _, r := range c.ReportedBy {
		if r == complainant {
			return *c, nil
		}
	}
	c.ReportedBy = append(c.ReportedBy, complainant)
	if len(c.ReportedBy) >= s.reportThreshold {
		c.Hidden = true
	}
	c.UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return Community{}, err
	}
	return *c, nil
}

func (s *Store) byGroupLocked(groupID string) int {
	for i := range s.disk.Communities {
		if s.disk.Communities[i].GroupID == groupID {
			return i
		}
	}
	return -1
}

func (s *Store) byIDLocked(id string) int {
	for i := range s.disk.Communities {
		if s.disk.Communities[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "communities", s.disk)
}

func randomID() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("communities: random id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
