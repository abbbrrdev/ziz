package mobileapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

const (
	SessionAbsoluteTTL = 90 * 24 * time.Hour
	SessionIdleTTL     = 30 * 24 * time.Hour
)

var ErrSessionInvalid = errors.New("mobile session expired or revoked")

func newSessionToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func liveSession(x session, now time.Time) bool {
	return x.Handle != "" && !x.CreatedAt.IsZero() && !x.LastActiveAt.IsZero() &&
		!now.Before(x.CreatedAt) && !now.Before(x.LastActiveAt) &&
		x.LastActiveAt.Before(x.CreatedAt.Add(SessionAbsoluteTTL)) &&
		now.Before(x.CreatedAt.Add(SessionAbsoluteTTL)) && now.Before(x.LastActiveAt.Add(SessionIdleTTL))
}

// IssueToken starts a new independent session; only its digest is persisted.
func (s *AuthStore) IssueToken(handle string) (string, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	key := hashString(token)
	old, existed := s.d.Sessions[key]
	s.d.Sessions[key] = session{Handle: handle, CreatedAt: now, LastActiveAt: now}
	if err := s.saveLocked(); err != nil {
		if existed {
			s.d.Sessions[key] = old
		} else {
			delete(s.d.Sessions, key)
		}
		return "", err
	}
	return token, nil
}

// Resolve updates activity durably before authorizing the request. A storage
// failure returns unauthorized and restores the last known committed value.
func (s *AuthStore) Resolve(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := hashString(token)
	old, ok := s.d.Sessions[key]
	now := s.now().UTC()
	if !ok || !liveSession(old, now) {
		return "", false
	}
	if now.Sub(old.LastActiveAt) < 5*time.Minute {
		return old.Handle, true
	}
	updated := old
	updated.LastActiveAt = now
	s.d.Sessions[key] = updated
	if err := s.saveLocked(); err != nil {
		s.d.Sessions[key] = old
		return "", false
	}
	return old.Handle, true
}

// RotateToken replaces the old bearer atomically, retaining the original
// absolute deadline. If the response is lost, the old bearer cannot be used;
// the client must sign in again rather than recover a potentially stolen token.
func (s *AuthStore) RotateToken(token string) (string, error) {
	fresh, err := newSessionToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	oldKey, newKey := hashString(token), hashString(fresh)
	old, ok := s.d.Sessions[oldKey]
	now := s.now().UTC()
	if !ok || !liveSession(old, now) {
		return "", ErrSessionInvalid
	}
	if _, exists := s.d.Sessions[newKey]; exists {
		return "", errors.New("mobile session token collision")
	}
	rotated := old
	rotated.LastActiveAt = now
	delete(s.d.Sessions, oldKey)
	s.d.Sessions[newKey] = rotated
	if err := s.saveLocked(); err != nil {
		delete(s.d.Sessions, newKey)
		s.d.Sessions[oldKey] = old
		return "", err
	}
	return fresh, nil
}

func (s *AuthStore) Revoke(token string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := hashString(token)
	old, found := s.d.Sessions[key]
	if !found {
		return false, nil
	}
	delete(s.d.Sessions, key)
	if err := s.saveLocked(); err != nil {
		s.d.Sessions[key] = old
		return false, err
	}
	return true, nil
}

// DeleteOwner removes all sessions and any pending code for the owner.
func (s *AuthStore) DeleteOwner(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := make(map[string]session)
	for key, sess := range s.d.Sessions {
		if sess.Handle == handle {
			old[key] = sess
			delete(s.d.Sessions, key)
		}
	}
	code, codeFound := s.d.Codes[handle]
	delete(s.d.Codes, handle)
	removed := len(old)
	if codeFound {
		removed++
	}
	if removed == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		for key, sess := range old {
			s.d.Sessions[key] = sess
		}
		if codeFound {
			s.d.Codes[handle] = code
		}
		return 0, err
	}
	return removed, nil
}

// RevokeAllForHandle invalidates every token and rotation family for an owner.
func (s *AuthStore) RevokeAllForHandle(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := make(map[string]session)
	for key, sess := range s.d.Sessions {
		if sess.Handle == handle {
			old[key] = sess
			delete(s.d.Sessions, key)
		}
	}
	if len(old) == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		for key, sess := range old {
			s.d.Sessions[key] = sess
		}
		return 0, err
	}
	return len(old), nil
}
