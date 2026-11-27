package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/rauan/ziz/internal/netguard"
)

var (
	ErrStaleGeneration       = errors.New("connector has changed")
	ErrRevocationPending     = errors.New("connector is disabled pending revocation")
	ErrRevocationFailed      = errors.New("provider revocation not confirmed; retry or revoke access in provider settings")
	ErrRevocationUnsupported = errors.New("provider has no revocation endpoint; revoke access in provider settings")
)

// Generation assigns a durable identifier to legacy records on first use.
func (s *Store) Generation(owner, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		x := &s.rows[i]
		if x.Owner != owner || x.Name != name {
			continue
		}
		if x.Generation == "" {
			g, err := randText(24)
			if err != nil {
				return "", err
			}
			x.Generation = g
			if err = s.saveLocked(); err != nil {
				x.Generation = ""
				return "", err
			}
		}
		return x.Generation, nil
	}
	return "", errors.New("connector not found")
}

// RevokeGeneration disables local use first and keeps encrypted credentials
// for retry unless the provider confirms revocation. The lock also prevents
// an in-flight refresh from restoring access after disabling the connector.
func (o *OAuth) RevokeGeneration(ctx context.Context, owner, name, generation string) error {
	if o.Store == nil || generation == "" {
		return ErrStaleGeneration
	}
	o.refreshMu.Lock()
	defer o.refreshMu.Unlock()
	s := o.Store
	s.mu.Lock()
	var x Connector
	found := false
	for i := range s.rows {
		row := &s.rows[i]
		if row.Owner != owner || row.Name != name {
			continue
		}
		if row.Generation != generation {
			s.mu.Unlock()
			return ErrStaleGeneration
		}
		row.Disabled = true
		if err := s.saveLocked(); err != nil {
			s.mu.Unlock()
			return err
		}
		x, found = *row, true
		break
	}
	s.mu.Unlock()
	if !found {
		return ErrStaleGeneration
	}
	if x.Auth == "oauth" {
		if x.OAuthGitHub {
			if err := o.revokeGitHub(ctx, x); err != nil {
				return err
			}
		} else {
			if x.OAuthRevocationEndpoint == "" {
				return ErrRevocationUnsupported
			}
			if err := o.revokeGeneric(ctx, x); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].Owner == owner && s.rows[i].Name == name && s.rows[i].Generation == generation {
			old := s.rows[i]
			s.rows = append(s.rows[:i], s.rows[i+1:]...)
			if err := s.saveLocked(); err != nil {
				s.rows = append(s.rows, old)
				return err
			}
			return nil
		}
	}
	return ErrStaleGeneration
}

func (o *OAuth) revokeGitHub(ctx context.Context, x Connector) error {
	if x.OAuthClientID == "" || x.OAuthClientID != o.githubClientID || o.githubClientSecret == "" || x.Token == "" {
		return ErrRevocationFailed
	}
	body, err := json.Marshal(map[string]string{"access_token": x.Token})
	if err != nil {
		return ErrRevocationFailed
	}
	endpoint := "https://api.github.com/applications/" + url.PathEscape(x.OAuthClientID) + "/grant"
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrRevocationFailed
	}
	req.SetBasicAuth(x.OAuthClientID, o.githubClientSecret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := netguard.NoRedirect(o.httpClient()).Do(req)
	if err != nil {
		return ErrRevocationFailed
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return ErrRevocationFailed
	}
	return nil
}

func (o *OAuth) revokeGeneric(ctx context.Context, x Connector) error {
	if err := SafeURL(ctx, x.OAuthRevocationEndpoint); err != nil {
		return ErrRevocationFailed
	}
	if x.OAuthClientID == "" || (x.RefreshToken == "" && x.Token == "") {
		return ErrRevocationFailed
	}
	for _, token := range []string{x.RefreshToken, x.Token} {
		if token == "" {
			continue
		}
		form := url.Values{"token": {token}, "client_id": {x.OAuthClientID}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, x.OAuthRevocationEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return ErrRevocationFailed
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := netguard.NoRedirect(o.httpClient()).Do(req)
		if err != nil {
			return ErrRevocationFailed
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return ErrRevocationFailed
		}
	}
	return nil
}
