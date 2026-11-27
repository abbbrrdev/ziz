package platonus

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/netguard"
)

// Store is one encrypted JSON file holding every person's Platonus
// credential, mirroring internal/connector's Store: one row per owner,
// the Password field encrypted at rest, atomic read/write under a mutex.
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	rows []Credential
}

func Open(dir string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("platonus storage needs ZIZ_SECRET_KEY")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "platonus.json"), key: key}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.rows); err != nil {
		return nil, err
	}
	for i := range s.rows {
		if s.rows[i].Password == "" {
			continue
		}
		p, err := crypt.DecryptContext(key, "platonus", s.rows[i].Password)
		if err != nil {
			return nil, err
		}
		s.rows[i].Password = string(p)
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	out := make([]Credential, len(s.rows))
	copy(out, s.rows)
	for i := range out {
		if out[i].Password == "" {
			continue
		}
		enc, err := crypt.EncryptContext(s.key, "platonus", []byte(out[i].Password))
		if err != nil {
			return err
		}
		out[i].Password = enc
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Set validates url and saves/replaces owner's credential (connecting again
// overwrites the previous one — there is only ever one Platonus account per
// person).
func (s *Store) Set(ctx context.Context, owner, rawURL, email, password string) (Credential, error) {
	rawURL = strings.TrimSpace(rawURL)
	email = strings.TrimSpace(email)
	if rawURL == "" || email == "" || password == "" {
		return Credential{}, errors.New("нужны ссылка на Platonus, email и пароль")
	}
	if err := netguard.ValidateHTTPSURL(ctx, rawURL); err != nil {
		return Credential{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Credential{Owner: owner, URL: rawURL, Email: email, Password: password, Added: time.Now()}
	found := false
	for i := range s.rows {
		if s.rows[i].Owner == owner {
			c.Added = s.rows[i].Added
			s.rows[i] = c
			found = true
			break
		}
	}
	if !found {
		s.rows = append(s.rows, c)
	}
	ret := c
	ret.Password = ""
	return ret, s.saveLocked()
}

// Get returns owner's credential (password included — only call this right
// before an actual login attempt) and whether one exists.
func (s *Store) Get(owner string) (Credential, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.rows {
		if c.Owner == owner {
			return c, true
		}
	}
	return Credential{}, false
}

// Status returns owner's credential with the password stripped, for display.
func (s *Store) Status(owner string) (Credential, bool) {
	c, ok := s.Get(owner)
	c.Password = ""
	return c, ok
}

// MarkChecked records the outcome of a login+scrape pass. changed reports
// whether snapshot differs from the previously stored one.
func (s *Store) MarkChecked(owner, snapshot, summary string, checkedAt time.Time) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].Owner != owner {
			continue
		}
		changed = s.rows[i].LastSnapshot != "" && s.rows[i].LastSnapshot != snapshot
		s.rows[i].LastSnapshot = snapshot
		s.rows[i].LastSummary = summary
		s.rows[i].LastChecked = checkedAt
		return changed, s.saveLocked()
	}
	return false, errors.New("platonus: owner not connected")
}

// All returns every stored credential (password included) — for the periodic
// checker in internal/app, which needs the password to log in.
func (s *Store) All() []Credential {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Credential(nil), s.rows...)
}

// Clear removes owner's credential ("отключи Platonus" / "забудь меня").
// Returns whether anything was removed.
func (s *Store) Clear(owner string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.rows {
		if c.Owner == owner {
			s.rows = append(s.rows[:i], s.rows[i+1:]...)
			return true, s.saveLocked()
		}
	}
	return false, nil
}
