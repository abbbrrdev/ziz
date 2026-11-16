package google

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Token returns a valid access token for handle, refreshing it first if it
// has expired. invalid_grant is persisted so later calls do not repeat refresh.
func (s *Service) Token(ctx context.Context, handle string) (string, error) {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok {
		return "", errors.New("почта не подключена — предложи connect_email")
	}
	if t.Invalid {
		return "", ErrInvalidGrant
	}
	if s.now().Before(t.Expiry.Add(-time.Minute)) {
		return t.AccessToken, nil
	}

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {t.RefreshToken},
		"client_id":     {s.cfg.ClientID},
		"client_secret": {s.cfg.ClientSecret},
	}
	var raw tokenResponse
	if err := s.postForm(ctx, s.TokenEndpoint, form, &raw); err != nil {
		if errors.Is(err, ErrInvalidGrant) {
			return s.handleInvalidGrant(ctx, handle, t.RefreshToken)
		}
		return "", fmt.Errorf("обновление токена: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	current, exists := s.tokens[handle] // re-read in case Callback raced us
	if !exists {
		return "", ErrInvalidGrant
	}
	if current.RefreshToken != t.RefreshToken {
		if !current.Invalid && s.now().Before(current.Expiry.Add(-time.Minute)) {
			return current.AccessToken, nil
		}
		return "", ErrInvalidGrant
	}
	if current.Invalid {
		return "", ErrInvalidGrant
	}
	t = current
	t.AccessToken = raw.AccessToken
	t.Expiry = s.now().Add(time.Duration(raw.ExpiresIn) * time.Second)
	if raw.Scope != "" {
		t.Scope = raw.Scope
	}
	s.tokens[handle] = t
	if err := s.save(); err != nil {
		return "", err
	}
	return t.AccessToken, nil
}

func (s *Service) handleInvalidGrant(ctx context.Context, handle, refreshToken string) (string, error) {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	if !ok {
		s.mu.Unlock()
		return "", ErrInvalidGrant
	}
	if t.RefreshToken != refreshToken {
		if !t.Invalid && s.now().Before(t.Expiry.Add(-time.Minute)) {
			s.mu.Unlock()
			return t.AccessToken, nil
		}
		s.mu.Unlock()
		return "", ErrInvalidGrant
	}
	if t.Invalid {
		s.mu.Unlock()
		return "", ErrInvalidGrant
	}
	t.Invalid = true
	s.tokens[handle] = t
	saveErr := s.save()
	handler := s.onInvalidGrant
	s.mu.Unlock()
	if handler != nil {
		handler(ctx, handle)
	}
	if saveErr != nil {
		return "", fmt.Errorf("%w (could not persist status: %v)", ErrInvalidGrant, saveErr)
	}
	return "", ErrInvalidGrant
}

// SetEmail records the account's address (e.g. from mail.Profile right after
// connecting), shown back to the person so they know which inbox is linked.
func (s *Service) SetEmail(handle, email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[handle]
	if !ok {
		return errors.New("почта не подключена")
	}
	t.Email = email
	s.tokens[handle] = t
	return s.save()
}

// Connected reports whether handle has an active Google grant.
func (s *Service) Connected(handle string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[handle]
	return ok && !t.Invalid
}

// Email is the connected account's address, if known.
func (s *Service) Email(handle string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens[handle].Email
}

// Scopes returns the scopes granted to the saved connection.
func (s *Service) Scopes(handle string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Fields(s.tokens[handle].Scope)
}

// HasScopes reports whether handle's grant already covers every scope.
func (s *Service) HasScopes(handle string, scopes []string) bool {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok || t.Invalid {
		return false
	}
	for _, sc := range scopes {
		if !t.hasScope(sc) {
			return false
		}
	}
	return true
}

// Handles lists everyone currently connected (for background polling).
func (s *Service) Handles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.tokens))
	for h, t := range s.tokens {
		if !t.Invalid {
			out = append(out, h)
		}
	}
	return out
}

// Disconnect revokes and forgets handle's grant. Revocation failing (e.g. the
// token was already invalid) doesn't stop the local record from being erased.
func (s *Service) Disconnect(ctx context.Context, handle string) error {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	_ = s.postForm(ctx, s.RevokeEndpoint, url.Values{"token": {t.RefreshToken}}, nil)
	s.mu.Lock()
	delete(s.tokens, handle)
	err := s.save()
	s.mu.Unlock()
	return err
}
