package mobileapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const (
	PushPlatformIOS     = "ios"
	PushPlatformAndroid = "android"

	pushFileVer    = 1
	pushRateWindow = time.Hour
	// pushDedupWindow guards against the same (handle, text) pair triggering
	// two Expo requests in quick succession — a safety net, not a
	// correctness mechanism, so it lives only in memory (see recent).
	pushDedupWindow = 10 * time.Second
)

var (
	ErrEmptyPushToken      = errors.New("нужен {\"token\"}")
	ErrInvalidPushPlatform = errors.New(`platform must be "ios" or "android"`)
)

// ValidPushPlatform reports whether platform is one Expo supports.
func ValidPushPlatform(platform string) bool {
	return platform == PushPlatformIOS || platform == PushPlatformAndroid
}

type pushEntry struct {
	Handle       string    `json:"handle"`
	Platform     string    `json:"platform"`
	RegisteredAt time.Time `json:"registered_at"`
}

type pushDisk struct {
	Version int                    `json:"version"`
	Tokens  map[string]pushEntry   `json:"tokens"` // Expo push token -> owner
	Limits  map[string][]time.Time `json:"limits"` // handle -> recent push timestamps (ZIZ_PUSH_PER_HOUR)
}

// PushStore persists Expo push tokens and the per-person hourly send budget
// in one AES-GCM encrypted file (data/mobile/push.json.enc), the same
// pattern as AuthStore — see docs/architecture/mobile-api.md.
type PushStore struct {
	mu   sync.Mutex
	path string
	key  []byte
	now  func() time.Time
	d    pushDisk

	recentMu sync.Mutex
	recent   map[string]time.Time
}

// OpenPushStore creates or opens data/mobile/push.json.enc. key must be the
// 32-byte ZIZ_SECRET_KEY, same as OpenAuthStore.
func OpenPushStore(dataDir string, key []byte) (*PushStore, error) {
	if len(key) != 32 {
		return nil, errors.New("mobileapi: ZIZ_SECRET_KEY is required")
	}
	dir := filepath.Join(dataDir, "mobile")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &PushStore{path: filepath.Join(dir, "push.json.enc"), key: key, now: time.Now, d: pushDisk{
		Tokens: map[string]pushEntry{}, Limits: map[string][]time.Time{},
	}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var wrapped encryptedFile
	if err := json.Unmarshal(b, &wrapped); err != nil {
		return nil, fmt.Errorf("mobileapi: parse push file: %w", err)
	}
	plain, err := crypt.DecryptContext(key, "mobile-push", wrapped.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("mobileapi: decrypt push file: %w", err)
	}
	var d pushDisk
	if err := json.Unmarshal(plain, &d); err != nil {
		return nil, fmt.Errorf("mobileapi: parse decrypted push file: %w", err)
	}
	if d.Tokens == nil {
		d.Tokens = map[string]pushEntry{}
	}
	if d.Limits == nil {
		d.Limits = map[string][]time.Time{}
	}
	s.d = d
	return s, nil
}

// SetClock overrides the store's notion of "now" — tests only.
func (s *PushStore) SetClock(now func() time.Time) { s.now = now }

func (s *PushStore) saveLocked() error {
	s.d.Version = pushFileVer
	plain, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.EncryptContext(s.key, "mobile-push", plain)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(encryptedFile{Version: pushFileVer, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Register records token as handle's device, replacing any previous owner
// of that same token (a device that signed out and back in as someone
// else keeps only its newest owner).
func (s *PushStore) Register(handle, token, platform string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrEmptyPushToken
	}
	if !ValidPushPlatform(platform) {
		return ErrInvalidPushPlatform
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Tokens[token] = pushEntry{Handle: handle, Platform: platform, RegisteredAt: s.now()}
	return s.saveLocked()
}

// Unregister removes token, but only when it currently belongs to handle —
// the app's own "DELETE /v1/mobile/push/register" on sign-out. ok is false
// if the token was already gone or belonged to someone else.
func (s *PushStore) Unregister(handle, token string) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, found := s.d.Tokens[token]
	if !found || e.Handle != handle {
		return false, nil
	}
	delete(s.d.Tokens, token)
	return true, s.saveLocked()
}

// RemoveToken deletes token unconditionally — Expo's DeviceNotRegistered
// cleanup, which has no owner handle to check against.
func (s *PushStore) RemoveToken(token string) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.d.Tokens[token]; !found {
		return false, nil
	}
	delete(s.d.Tokens, token)
	return true, s.saveLocked()
}

// PushTarget is one of handle's registered devices.
type PushTarget struct{ Token, Platform string }

// TokensFor lists every device currently registered to handle.
func (s *PushStore) TokensFor(handle string) []PushTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PushTarget
	for token, e := range s.d.Tokens {
		if e.Handle == handle {
			out = append(out, PushTarget{Token: token, Platform: e.Platform})
		}
	}
	return out
}

// Allow records one more push for handle and reports whether it stays
// within max per rolling hour (ZIZ_PUSH_PER_HOUR) — the same sliding-window
// shape as AuthStore.Allow.
func (s *PushStore) Allow(handle string, max int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-pushRateWindow)
	kept := s.d.Limits[handle][:0]
	for _, t := range s.d.Limits[handle] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		s.d.Limits[handle] = kept
		return false, nil
	}
	s.d.Limits[handle] = append(kept, now)
	return true, s.saveLocked()
}

// ShouldSend reports whether (handle, text) was not already pushed within
// pushDedupWindow, recording this attempt either way. Not persisted: losing
// this debounce across a restart is harmless, unlike losing the hourly
// budget would be.
func (s *PushStore) ShouldSend(handle, text string) bool {
	key := handle + "\x00" + text
	now := s.now()
	s.recentMu.Lock()
	defer s.recentMu.Unlock()
	if s.recent == nil {
		s.recent = map[string]time.Time{}
	}
	if last, ok := s.recent[key]; ok && now.Sub(last) < pushDedupWindow {
		return false
	}
	s.recent[key] = now
	for k, t := range s.recent {
		if now.Sub(t) > pushDedupWindow {
			delete(s.recent, k)
		}
	}
	return true
}

// DeleteOwner removes every token and rate-limit record for handle —
// "удали все мои данные" and the account-wide "выйди из приложения".
func (s *PushStore) DeleteOwner(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for token, e := range s.d.Tokens {
		if e.Handle == handle {
			delete(s.d.Tokens, token)
			removed++
		}
	}
	if _, ok := s.d.Limits[handle]; ok {
		delete(s.d.Limits, handle)
		removed++
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}
