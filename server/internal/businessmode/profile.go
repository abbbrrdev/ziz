// Package businessmode contains data for a company, isolated from personal Ziz.
package businessmode

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rauan/ziz/internal/crypt"
)

type Permission string

const (
	None       Permission = "none"
	Book       Permission = "book"
	Reschedule Permission = "book+reschedule"
	Cancel     Permission = "book+reschedule+cancel"
)

type Service struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Price           string `json:"price"`
	DurationMinutes int    `json:"duration_minutes"`
}
type Staff struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type FAQ struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type Profile struct {
	Disabled         bool       `json:"disabled,omitempty"`
	OwnerID          int64      `json:"owner_id"`
	ConnectionID     string     `json:"connection_id"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	Address          string     `json:"address"`
	Schedule         string     `json:"schedule"`
	Services         []Service  `json:"services"`
	Staff            []Staff    `json:"staff"`
	Tone             string     `json:"tone"`
	FAQs             []FAQ      `json:"faqs"`
	Rules            string     `json:"rules"`
	AdminContact     string     `json:"admin_contact"`
	Permission       Permission `json:"permission"`
	Provider         string     `json:"provider"`
	AltegioCompanyID string     `json:"altegio_company_id,omitempty"`
	AltegioToken     string     `json:"altegio_token,omitempty"`
}

func (p Permission) Allows(action string) bool {
	switch action {
	case "book":
		return p == Book || p == Reschedule || p == Cancel
	case "reschedule":
		return p == Reschedule || p == Cancel
	case "cancel":
		return p == Cancel
	}
	return false
}
func (p Profile) validate() error {
	if p.OwnerID == 0 || strings.TrimSpace(p.ConnectionID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("company requires owner, connection and name")
	}
	switch p.Permission {
	case None, Book, Reschedule, Cancel:
	default:
		return errors.New("invalid company permission")
	}
	return nil
}

type Store struct {
	mu       sync.Mutex
	path     string
	key      []byte
	profiles map[string]Profile
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "business_mode.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "business_mode.json"), key: append([]byte(nil), key...), profiles: map[string]Profile{}}
	if err := crypt.LoadJSON(s.path, s.key, "business-mode", &s.profiles); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.profiles == nil {
		s.profiles = map[string]Profile{}
	}
	return s, nil
}
func clone(p Profile) Profile {
	p.Services = append([]Service(nil), p.Services...)
	p.Staff = append([]Staff(nil), p.Staff...)
	p.FAQs = append([]FAQ(nil), p.FAQs...)
	return p
}
func (s *Store) Put(owner int64, p Profile) error {
	if err := p.validate(); err != nil {
		return err
	}
	if owner == 0 || p.OwnerID != owner {
		return errors.New("company owner mismatch")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.profiles[p.ConnectionID]; ok && old.OwnerID != owner {
		return errors.New("connection belongs to another owner")
	}
	previous, existed := s.profiles[p.ConnectionID]
	s.profiles[p.ConnectionID] = clone(p)
	if err := crypt.SaveJSON(s.path, s.key, "business-mode", s.profiles); err != nil {
		if existed {
			s.profiles[p.ConnectionID] = previous
		} else {
			delete(s.profiles, p.ConnectionID)
		}
		return err
	}
	return nil
}
func (s *Store) Get(owner int64, connection string) (Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.profiles[connection]
	if !ok || owner == 0 || p.OwnerID != owner {
		return Profile{}, false
	}
	return clone(p), true
}
func (s *Store) Delete(owner int64, connection string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.profiles[connection]
	if !ok || owner == 0 || p.OwnerID != owner {
		return errors.New("company not found")
	}
	delete(s.profiles, connection)
	if err := crypt.SaveJSON(s.path, s.key, "business-mode", s.profiles); err != nil {
		s.profiles[connection] = p
		return err
	}
	return nil
}
