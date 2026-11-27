// Package connector stores per-person MCP endpoints. Secrets are encrypted at rest.
package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/netguard"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const MaxPerOwner = 5

type Connector struct {
	Owner                   string     `json:"owner"`
	Name                    string     `json:"name"`
	URL                     string     `json:"url"`
	Auth                    string     `json:"auth"`
	Token                   string     `json:"token,omitempty"`
	RefreshToken            string     `json:"refresh_token,omitempty"`
	ExpiresAt               time.Time  `json:"expires_at,omitempty"`
	OAuthTokenEndpoint      string     `json:"oauth_token_endpoint,omitempty"`
	OAuthRevocationEndpoint string     `json:"oauth_revocation_endpoint,omitempty"`
	Generation              string     `json:"generation,omitempty"`
	Disabled                bool       `json:"disabled,omitempty"`
	OAuthClientID           string     `json:"oauth_client_id,omitempty"`
	OAuthGitHub             bool       `json:"oauth_github,omitempty"`
	Tools                   []mcp.Tool `json:"tools,omitempty"`
	Added                   time.Time  `json:"added"`
	Checked                 time.Time  `json:"checked,omitempty"`
}
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	rows []Connector
}

func Open(dir string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("connector storage needs ZIZ_SECRET_KEY")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	s := &Store{path: filepath.Join(dir, "connectors.json"), key: key}
	b, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &s.rows); e != nil {
		return nil, e
	}
	for i := range s.rows {
		if s.rows[i].Token != "" {
			p, e := crypt.DecryptContext(key, "connector", s.rows[i].Token)
			if e != nil {
				return nil, e
			}
			s.rows[i].Token = string(p)
		}
		if s.rows[i].RefreshToken != "" {
			p, e := crypt.DecryptContext(key, "connector", s.rows[i].RefreshToken)
			if e != nil {
				return nil, e
			}
			s.rows[i].RefreshToken = string(p)
		}
	}
	return s, nil
}
func (s *Store) saveLocked() error {
	out := slices.Clone(s.rows)
	for i := range out {
		if out[i].Token != "" {
			x, e := crypt.EncryptContext(s.key, "connector", []byte(out[i].Token))
			if e != nil {
				return e
			}
			out[i].Token = x
		}
		if out[i].RefreshToken != "" {
			x, e := crypt.EncryptContext(s.key, "connector", []byte(out[i].RefreshToken))
			if e != nil {
				return e
			}
			out[i].RefreshToken = x
		}
	}
	b, e := json.MarshalIndent(out, "", "  ")
	if e != nil {
		return e
	}
	tmp := s.path + ".tmp"
	if e = os.WriteFile(tmp, b, 0600); e != nil {
		return e
	}
	return os.Rename(tmp, s.path)
}
func (s *Store) List(owner string) []Connector {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Connector
	for _, x := range s.rows {
		if x.Owner == owner {
			x.Token = ""
			x.RefreshToken = ""
			out = append(out, x)
		}
	}
	return out
}
func (s *Store) Add(ctx context.Context, x Connector) (Connector, error) {
	if e := SafeURL(ctx, x.URL); e != nil {
		return Connector{}, e
	}
	if x.Auth != "none" && x.Auth != "bearer" && x.Auth != "oauth" {
		return Connector{}, errors.New("bad auth")
	}
	if x.Auth == "bearer" && x.Token == "" {
		return Connector{}, errors.New("missing bearer token")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, v := range s.rows {
		if v.Owner == x.Owner {
			n++
		}
		if v.Owner == x.Owner && v.Name == x.Name {
			return Connector{}, errors.New("connector already exists")
		}
	}
	if n >= MaxPerOwner {
		return Connector{}, fmt.Errorf("connector limit reached (%d)", MaxPerOwner)
	}
	generation, err := randText(24)
	if err != nil {
		return Connector{}, err
	}
	x.Generation = generation
	x.Added = time.Now()
	s.rows = append(s.rows, x)
	ret := x
	ret.Token = ""
	ret.RefreshToken = ""
	if err := s.saveLocked(); err != nil {
		s.rows = s.rows[:len(s.rows)-1]
		return Connector{}, err
	}
	return ret, nil
}

// UpdateOAuthTokens atomically rotates an OAuth access token and optional
// refresh token. Empty refresh means the provider left the old one valid.
func (s *Store) UpdateOAuthTokens(owner, name, access, refresh string, expiresAt time.Time) (Connector, error) {
	if access == "" {
		return Connector{}, errors.New("missing OAuth access token")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].Owner != owner || s.rows[i].Name != name {
			continue
		}
		if s.rows[i].Disabled {
			return Connector{}, ErrRevocationPending
		}
		if s.rows[i].Auth != "oauth" {
			return Connector{}, errors.New("connector does not use OAuth")
		}
		s.rows[i].Token = access
		if refresh != "" {
			s.rows[i].RefreshToken = refresh
		}
		s.rows[i].ExpiresAt = expiresAt
		if err := s.saveLocked(); err != nil {
			return Connector{}, err
		}
		return s.rows[i], nil
	}
	return Connector{}, errors.New("connector not found")
}
func (s *Store) Remove(owner, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.rows, func(x Connector) bool { return x.Owner == owner && x.Name == name })
	if i < 0 {
		return errors.New("connector not found")
	}
	s.rows = slices.Delete(s.rows, i, i+1)
	return s.saveLocked()
}
func (s *Store) Get(owner, name string) (Connector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.rows {
		if x.Owner == owner && x.Name == name {
			if x.Disabled {
				return Connector{}, ErrRevocationPending
			}
			return x, nil
		}
	}
	return Connector{}, errors.New("connector not found")
}
func (s *Store) SetTools(owner, name string, tools []mcp.Tool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].Owner == owner && s.rows[i].Name == name {
			s.rows[i].Tools = slices.Clone(tools)
			s.rows[i].Checked = time.Now()
			return s.saveLocked()
		}
	}
	return errors.New("connector not found")
}
func SafeURL(ctx context.Context, raw string) error {
	return netguard.ValidateHTTPSURL(ctx, raw)
}
