package mobileapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const (
	CodeTTL       = 10 * time.Minute
	CodeAttempts  = 5
	CodeBlockFor  = 15 * time.Minute
	RateLimitMax  = 5
	RateLimitWin  = time.Hour
	authFileVer   = 1
	tokenBytes    = 32
	codeDigitsLen = 6
)

var (
	ErrNoPendingCode = errors.New("Код не запрашивался")
	ErrCodeExpired   = errors.New("Код истёк, запросите новый")
	ErrCodeWrong     = errors.New("Код не подошёл")
	ErrCodeBlocked   = errors.New("Слишком много попыток, подождите 15 минут")
	ErrRateLimited   = errors.New("Слишком много запросов кода, попробуйте позже")
)

type session struct {
	Handle    string    `json:"handle"`
	CreatedAt time.Time `json:"created_at"`
}

type pendingCode struct {
	CodeHash     string    `json:"code_hash"`
	ExpiresAt    time.Time `json:"expires_at"`
	Attempts     int       `json:"attempts"`
	BlockedUntil time.Time `json:"blocked_until,omitempty"`
}

type authDisk struct {
	Version  int                    `json:"version"`
	Sessions map[string]session     `json:"sessions"`
	Codes    map[string]pendingCode `json:"codes"`
	Limits   map[string][]time.Time `json:"limits"`
}

type encryptedFile struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}

// AuthStore persists sign-in codes, bearer-token sessions and request-rate
// counters in one AES-GCM encrypted file (data/mobile/auth.json.enc) — the
// token itself is never stored, only its SHA-256 hash, inside that encrypted
// blob (docs/tasks/48-mobile-api.md: "токен хранить хэшем, шифруем как
// остальные данные").
type AuthStore struct {
	mu   sync.Mutex
	path string
	key  []byte
	now  func() time.Time
	d    authDisk
}

// OpenAuthStore creates or opens data/mobile/auth.json.enc. key must be the
// 32-byte ZIZ_SECRET_KEY — callers must refuse to start the mobile feature
// without it (see config.Load).
func OpenAuthStore(dataDir string, key []byte) (*AuthStore, error) {
	if len(key) != 32 {
		return nil, errors.New("mobileapi: ZIZ_SECRET_KEY is required")
	}
	dir := filepath.Join(dataDir, "mobile")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &AuthStore{path: filepath.Join(dir, "auth.json.enc"), key: key, now: time.Now, d: authDisk{
		Sessions: map[string]session{}, Codes: map[string]pendingCode{}, Limits: map[string][]time.Time{},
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
		return nil, fmt.Errorf("mobileapi: parse auth file: %w", err)
	}
	plain, err := crypt.Decrypt(key, wrapped.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("mobileapi: decrypt auth file: %w", err)
	}
	var d authDisk
	if err := json.Unmarshal(plain, &d); err != nil {
		return nil, fmt.Errorf("mobileapi: parse decrypted auth file: %w", err)
	}
	if d.Sessions == nil {
		d.Sessions = map[string]session{}
	}
	if d.Codes == nil {
		d.Codes = map[string]pendingCode{}
	}
	if d.Limits == nil {
		d.Limits = map[string][]time.Time{}
	}
	s.d = d
	return s, nil
}

// SetClock overrides the store's notion of "now" — tests only.
func (s *AuthStore) SetClock(now func() time.Time) { s.now = now }

func (s *AuthStore) saveLocked() error {
	s.d.Version = authFileVer
	plain, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.Encrypt(s.key, plain)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(encryptedFile{Version: authFileVer, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Allow records one more request under key (e.g. "h:"+handle or "ip:"+addr)
// and reports whether it stays within RateLimitMax per RateLimitWin. Denied
// attempts are not recorded, so a blocked caller does not get to "use up"
// the window of a future, legitimate one.
func (s *AuthStore) Allow(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-RateLimitWin)
	kept := s.d.Limits[key][:0]
	for _, t := range s.d.Limits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= RateLimitMax {
		s.d.Limits[key] = kept
		return false, nil
	}
	s.d.Limits[key] = append(kept, now)
	return true, s.saveLocked()
}

// IssueCode replaces any pending code for handle with a fresh one (clearing
// previous attempts/block — a new code is a new chance, and requesting one
// is itself already rate-limited by Allow) and returns the plaintext digits
// to send through the person's channel. The code is never persisted in the
// clear, only its hash.
func (s *AuthStore) IssueCode(handle string) (string, error) {
	code, err := randomDigits(codeDigitsLen)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.d.Codes[handle] = pendingCode{CodeHash: hashString(code), ExpiresAt: now.Add(CodeTTL)}
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return code, nil
}

// VerifyCode checks code against the pending one for handle. A wrong guess
// counts toward CodeAttempts before a CodeBlockFor cool-down; success
// consumes the code so it cannot be replayed.
func (s *AuthStore) VerifyCode(handle, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	entry, ok := s.d.Codes[handle]
	if !ok {
		return ErrNoPendingCode
	}
	if !entry.BlockedUntil.IsZero() && now.Before(entry.BlockedUntil) {
		return ErrCodeBlocked
	}
	if now.After(entry.ExpiresAt) {
		delete(s.d.Codes, handle)
		_ = s.saveLocked()
		return ErrCodeExpired
	}
	if entry.CodeHash != hashString(code) {
		entry.Attempts++
		if entry.Attempts >= CodeAttempts {
			entry.BlockedUntil = now.Add(CodeBlockFor)
		}
		s.d.Codes[handle] = entry
		if err := s.saveLocked(); err != nil {
			return err
		}
		if !entry.BlockedUntil.IsZero() {
			return ErrCodeBlocked
		}
		return ErrCodeWrong
	}
	delete(s.d.Codes, handle)
	return s.saveLocked()
}

// IssueToken mints a new bearer token for handle. Only its hash is stored.
func (s *AuthStore) IssueToken(handle string) (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Sessions[hashString(token)] = session{Handle: handle, CreatedAt: s.now()}
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return token, nil
}

// Resolve maps a bearer token to its owner's handle. ok is false for a
// missing, malformed or revoked token.
func (s *AuthStore) Resolve(token string) (handle string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, found := s.d.Sessions[hashString(token)]
	return sess.Handle, found
}

// Revoke removes one session (POST /v1/mobile/auth/logout, or "выйди из
// приложения" in chat). ok is false if the token was already gone.
func (s *AuthStore) Revoke(token string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := hashString(token)
	if _, found := s.d.Sessions[key]; !found {
		return false, nil
	}
	delete(s.d.Sessions, key)
	return true, s.saveLocked()
}

// DeleteOwner removes every session and any pending code for handle — the
// "удали все мои данные" boundary (internal/app's myDataManager).
func (s *AuthStore) DeleteOwner(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for key, sess := range s.d.Sessions {
		if sess.Handle == handle {
			delete(s.d.Sessions, key)
			removed++
		}
	}
	if _, ok := s.d.Codes[handle]; ok {
		delete(s.d.Codes, handle)
		removed++
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

// RevokeAllForHandle logs every session of handle out at once ("выйди из
// приложения" said in chat, without the app's own token at hand).
func (s *AuthStore) RevokeAllForHandle(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for key, sess := range s.d.Sessions {
		if sess.Handle == handle {
			delete(s.d.Sessions, key)
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomDigits(n int) (string, error) {
	b := make([]byte, n)
	out := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i, v := range b {
		out[i] = '0' + v%10
	}
	return string(out), nil
}
