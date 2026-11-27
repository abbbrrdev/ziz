package google

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/rauan/ziz/internal/netguard"
)

var (
	// ErrStaleGeneration means the notice refers to an older grant.
	ErrStaleGeneration = errors.New("google connection has changed")
	// ErrRevocationFailed means local use is disabled, but Google did not confirm revocation.
	ErrRevocationFailed = errors.New("google revocation not confirmed; retry or revoke access in Google account settings")
)

// Generation returns an opaque identifier which changes on every successful
// authorization. Legacy grants are assigned one durably on first use.
func (s *Service) Generation(handle string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[handle]
	if !ok {
		return "", errors.New("google connection not found")
	}
	if t.Generation == "" {
		g, err := randomURLSafe(24)
		if err != nil {
			return "", err
		}
		old := t
		t.Generation = g
		s.tokens[handle] = t
		if err = s.save(); err != nil {
			s.tokens[handle] = old
			return "", err
		}
	}
	return t.Generation, nil
}

// Disconnect revokes the current grant. A failed remote revoke is retained in
// encrypted storage for retry and the local connection is disabled immediately.
func (s *Service) Disconnect(ctx context.Context, handle string) error {
	generation, err := s.Generation(handle)
	if err != nil {
		s.mu.Lock()
		_, exists := s.tokens[handle]
		s.mu.Unlock()
		if !exists {
			return nil
		}
		return err
	}
	return s.DisconnectGeneration(ctx, handle, generation)
}

// DisconnectGeneration only revokes the precise grant identified by a notice.
// grantMu serializes revocation with code exchange and grant replacement.
func (s *Service) DisconnectGeneration(ctx context.Context, handle, generation string) error {
	if generation == "" {
		return ErrStaleGeneration
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	s.mu.Lock()
	t, ok := s.tokens[handle]
	if !ok || t.Generation != generation {
		s.mu.Unlock()
		return ErrStaleGeneration
	}
	t.Invalid = true
	t.RevocationPending = true
	s.tokens[handle] = t
	if err := s.save(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	token := t.RefreshToken
	if token == "" {
		token = t.AccessToken
	}
	if token == "" {
		return ErrRevocationFailed
	}
	body := url.Values{"token": {token}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.RevokeEndpoint, strings.NewReader(body))
	if err != nil {
		return ErrRevocationFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := netguard.NoRedirect(s.http).Do(req)
	if err != nil {
		return ErrRevocationFailed
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrRevocationFailed
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.tokens[handle]
	if !ok || current.Generation != generation {
		return ErrStaleGeneration
	}
	delete(s.tokens, handle)
	if err := s.save(); err != nil {
		s.tokens[handle] = current
		return err
	}
	return nil
}
