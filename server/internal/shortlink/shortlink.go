// Package shortlink turns a long map URL (2GIS, Google Maps, OpenStreetMap)
// into a short /l/<id> link Ziz can put in a message instead of ever
// printing raw coordinates. Only a server-built map link may be shortened —
// never an arbitrary model- or person-supplied URL — so Create checks the
// host against a fixed allowlist.
package shortlink

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
)

// allowedHosts are the only destinations a shortlink may point to: map
// services that show a place from coordinates.
var allowedHosts = map[string]bool{
	"2gis.kz":               true,
	"www.2gis.kz":           true,
	"www.google.com":        true,
	"maps.google.com":       true,
	"openstreetmap.org":     true,
	"www.openstreetmap.org": true,
}

type disk struct {
	Links map[string]string `json:"links"`
}

// Store persists data/shortlinks.json atomically, the same way
// internal/action and internal/task do.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "shortlinks.json"), disk: disk{Links: map[string]string{}}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	if s.disk.Links == nil {
		s.disk.Links = map[string]string{}
	}
	return s, nil
}

// Create stores longURL and returns a short id for it. longURL must be
// https and point at one of allowedHosts.
func (s *Store) Create(longURL string) (string, error) {
	u, err := url.Parse(longURL)
	if err != nil || u.Scheme != "https" || !allowedHosts[u.Host] {
		return "", fmt.Errorf("shortlink: недопустимый адрес %q", longURL)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := newID()
	s.disk.Links[id] = longURL
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return id, nil
}

// Resolve returns the long URL behind a short id.
func (s *Store) Resolve(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.disk.Links[id]
	return u, ok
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
	b := make([]byte, 9)
	if _, err := rand.Read(b); err == nil {
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return fmt.Sprintf("l%x", os.Getpid())
}
