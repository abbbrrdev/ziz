// Package heroes provides encrypted storage for heroes and isolated conversations.
package heroes

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

var (
	ErrNotFound = errors.New("hero not found")
	ErrInvalid  = errors.New("invalid hero")
	ErrRevision = errors.New("hero revision changed")
)

type Hero struct {
	ID                string    `json:"id"`
	Owner             string    `json:"-"`
	Name              string    `json:"name"`
	Bio               string    `json:"bio"`
	Color             string    `json:"color"`
	Icon              string    `json:"icon"`
	Traits            []string  `json:"traits"`
	Voice             string    `json:"voice"`
	WritesFirst       bool      `json:"writesFirst"`
	CanCall           bool      `json:"canCall"`
	Visibility        string    `json:"visibility"`
	PublicationStatus string    `json:"publicationStatus"`
	Revision          uint64    `json:"revision"`
	CreatedAt         time.Time `json:"createdAt"`
}

type Message struct {
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// storedHero keeps the owner encrypted without exposing it through Hero's JSON.
type storedHero struct {
	Hero           Hero      `json:"hero"`
	Owner          string    `json:"owner"`
	LastInitiative time.Time `json:"lastInitiative,omitempty"`
}
type conversation struct {
	Messages            []Message `json:"messages"`
	Disabled            bool      `json:"disabled"`
	Minor               bool      `json:"minor,omitempty"`
	LastInitiative      time.Time `json:"lastInitiative"`
	CommittedInitiative time.Time `json:"committedInitiative,omitempty"`
}
type disk struct {
	Version       int                                `json:"version"`
	Heroes        map[string]storedHero              `json:"heroes"`
	Conversations map[string]map[string]conversation `json:"conversations"`
}
type envelope struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	now  func() time.Time
	d    disk
}

func OpenStore(dataDir string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("heroes: ZIZ_SECRET_KEY is required")
	}
	dir := filepath.Join(dataDir, "mobile")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "heroes.json.enc"), key: append([]byte(nil), key...), now: time.Now, d: disk{Version: 1, Heroes: map[string]storedHero{}, Conversations: map[string]map[string]conversation{}}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var e envelope
	if err = json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("heroes: parse envelope: %w", err)
	}
	if e.Version != 1 {
		return nil, errors.New("heroes: unsupported envelope version")
	}
	plain, err := crypt.DecryptContext(s.key, "heroes", e.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("heroes: decrypt: %w", err)
	}
	if err = json.Unmarshal(plain, &s.d); err != nil {
		return nil, fmt.Errorf("heroes: parse data: %w", err)
	}
	if s.d.Version != 1 {
		return nil, errors.New("heroes: unsupported data version")
	}
	if s.d.Heroes == nil {
		s.d.Heroes = map[string]storedHero{}
	}
	if s.d.Conversations == nil {
		s.d.Conversations = map[string]map[string]conversation{}
	}
	for id, h := range s.d.Heroes {
		if h.Hero.Visibility == "friends" {
			h.Hero.Visibility = "me"
			s.d.Heroes[id] = h
		}
	}
	// Recover the global limit from older per-viewer reservations.
	for _, conversations := range s.d.Conversations {
		for id, c := range conversations {
			h, ok := s.d.Heroes[id]
			if ok && c.LastInitiative.After(h.LastInitiative) {
				h.LastInitiative = c.LastInitiative
				s.d.Heroes[id] = h
			}
		}
	}
	return s, nil
}

// SetClock replaces the clock for tests.
func (s *Store) SetClock(now func() time.Time) { s.mu.Lock(); defer s.mu.Unlock(); s.now = now }
func (s *Store) save(d disk) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	c, err := crypt.EncryptContext(s.key, "heroes", b)
	if err != nil {
		return err
	}
	b, err = json.Marshal(envelope{1, c})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".heroes-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, s.path)
}

// clone gives each mutation a transactional copy, so failed writes leave memory unchanged.
func (s *Store) clone() disk {
	d := disk{Version: 1, Heroes: make(map[string]storedHero, len(s.d.Heroes)), Conversations: make(map[string]map[string]conversation, len(s.d.Conversations))}
	for k, v := range s.d.Heroes {
		v.Hero.Traits = append([]string(nil), v.Hero.Traits...)
		d.Heroes[k] = v
	}
	for viewer, byHero := range s.d.Conversations {
		m := make(map[string]conversation, len(byHero))
		for id, c := range byHero {
			c.Messages = append([]Message(nil), c.Messages...)
			m[id] = c
		}
		d.Conversations[viewer] = m
	}
	return d
}
func (s *Store) commit(d disk) error {
	if err := s.save(d); err != nil {
		return err
	}
	s.d = d
	return nil
}
func valid(h Hero) bool {
	return strings.TrimSpace(h.Name) != "" && len(h.Name) <= 200 && len(h.Bio) <= 10000 && (h.Visibility == "me" || h.Visibility == "all")
}
func copyHero(sh storedHero) Hero {
	h := sh.Hero
	h.Owner = sh.Owner
	h.Traits = append([]string(nil), h.Traits...)
	return h
}
func visible(sh storedHero, viewer string) bool {
	return viewer != "" && (sh.Owner == viewer || (sh.Hero.Visibility == "all" && sh.Hero.PublicationStatus == "approved"))
}
func (s *Store) Create(owner string, h Hero) (Hero, error) {
	if owner == "" || !valid(h) {
		return Hero{}, ErrInvalid
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Hero{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h.ID = hex.EncodeToString(b[:])
	h.Owner = owner
	h.CreatedAt = s.now()
	h.Revision = 1
	h.PublicationStatus = "pending"
	h.Traits = append([]string(nil), h.Traits...)
	d := s.clone()
	d.Heroes[h.ID] = storedHero{Hero: h, Owner: owner}
	if err := s.commit(d); err != nil {
		return Hero{}, err
	}
	return copyHero(d.Heroes[h.ID]), nil
}
func (s *Store) Get(viewer, id string) (Hero, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return Hero{}, false
	}
	return copyHero(h), true
}
func (s *Store) Public(id string) (Hero, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || h.Hero.Visibility != "all" || h.Hero.PublicationStatus != "approved" {
		return Hero{}, false
	}
	return copyHero(h), true
}
func (s *Store) List(viewer string) []Hero {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Hero{}
	for _, h := range s.d.Heroes {
		if visible(h, viewer) {
			out = append(out, copyHero(h))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}
func (s *Store) Update(owner, id string, h Hero) (Hero, error) {
	if !valid(h) {
		return Hero{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.d.Heroes[id]
	if !ok || old.Owner != owner || owner == "" {
		return Hero{}, ErrNotFound
	}
	h.ID = id
	h.Owner = owner
	h.CreatedAt = old.Hero.CreatedAt
	h.Revision = old.Hero.Revision + 1
	h.PublicationStatus = "pending"
	h.Traits = append([]string(nil), h.Traits...)
	d := s.clone()
	d.Heroes[id] = storedHero{Hero: h, Owner: owner, LastInitiative: old.LastInitiative}
	if err := s.commit(d); err != nil {
		return Hero{}, err
	}
	return copyHero(d.Heroes[id]), nil
}
func (s *Store) SetPublication(owner, id, status string, revision uint64) error {
	if status != "pending" && status != "approved" && status != "rejected" {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || h.Owner != owner || owner == "" {
		return ErrNotFound
	}
	if h.Hero.Revision != revision || h.Hero.PublicationStatus != "pending" {
		return ErrRevision
	}
	d := s.clone()
	h.Hero.PublicationStatus = status
	d.Heroes[id] = h
	return s.commit(d)
}
func (s *Store) Delete(owner, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || h.Owner != owner || owner == "" {
		return false, nil
	}
	d := s.clone()
	delete(d.Heroes, id)
	for viewer, m := range d.Conversations {
		delete(m, id)
		if len(m) == 0 {
			delete(d.Conversations, viewer)
		}
	}
	if err := s.commit(d); err != nil {
		return false, err
	}
	return true, nil
}
func (s *Store) DeleteOwner(owner string) (int, error) {
	if owner == "" {
		return 0, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.clone()
	count := 0
	for id, h := range d.Heroes {
		if h.Owner == owner {
			delete(d.Heroes, id)
			count++
			for viewer, m := range d.Conversations {
				delete(m, id)
				if len(m) == 0 {
					delete(d.Conversations, viewer)
				}
			}
		}
	}
	if _, ok := d.Conversations[owner]; ok {
		delete(d.Conversations, owner)
		count++
	}
	if count == 0 {
		return 0, nil
	}
	if err := s.commit(d); err != nil {
		return 0, err
	}
	return count, nil
}
