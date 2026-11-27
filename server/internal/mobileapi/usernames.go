package mobileapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rauan/ziz/internal/crypt"
)

const usernamesFileVer = 1

type usernamesDisk struct {
	Version    int               `json:"version"`
	ByUsername map[string]string `json:"by_username"` // lowercase username (no "@") -> handle
}

// UsernameStore maps a Telegram @username to the handle ("tg:<id>") that
// last used it — the Bot API's getChat does not resolve an arbitrary
// personal user's username, so this is built up instead from every incoming
// Telegram message (see (*app).startTelegram), not looked up live. Mobile
// sign-in (internal/app/mobile_http.go) reads it to turn "@username" typed
// in Settings into a handle. Encrypted (AES-GCM, ZIZ_SECRET_KEY) like
// internal/mobileapi's other stores — a username is a weaker but still
// personal identifier.
type UsernameStore struct {
	mu   sync.Mutex
	path string
	key  []byte
	d    usernamesDisk
}

// OpenUsernameStore creates or opens data/mobile/usernames.json.enc.
func OpenUsernameStore(dataDir string, key []byte) (*UsernameStore, error) {
	if len(key) != 32 {
		return nil, errors.New("mobileapi: ZIZ_SECRET_KEY is required")
	}
	dir := filepath.Join(dataDir, "mobile")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &UsernameStore{path: filepath.Join(dir, "usernames.json.enc"), key: key, d: usernamesDisk{ByUsername: map[string]string{}}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var wrapped encryptedFile
	if err := json.Unmarshal(b, &wrapped); err != nil {
		return nil, fmt.Errorf("mobileapi: parse usernames file: %w", err)
	}
	plain, err := crypt.DecryptContext(key, "mobile-usernames", wrapped.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("mobileapi: decrypt usernames file: %w", err)
	}
	var d usernamesDisk
	if err := json.Unmarshal(plain, &d); err != nil {
		return nil, fmt.Errorf("mobileapi: parse decrypted usernames file: %w", err)
	}
	if d.ByUsername == nil {
		d.ByUsername = map[string]string{}
	}
	s.d = d
	return s, nil
}

func (s *UsernameStore) saveLocked() error {
	s.d.Version = usernamesFileVer
	plain, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.EncryptContext(s.key, "mobile-usernames", plain)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(encryptedFile{Version: usernamesFileVer, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username), "@"))
}

// Set records that username currently belongs to handle, called on every
// incoming Telegram message. A no-op if that's already on record. Any other
// username this same handle was previously on record under is dropped —
// a person can only have one Telegram username at a time, so an old one no
// longer resolving to them is the point of "updates when the username changes".
func (s *UsernameStore) Set(username, handle string) error {
	username = normalizeUsername(username)
	if username == "" || handle == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if s.d.ByUsername[username] != handle {
		s.d.ByUsername[username] = handle
		changed = true
	}
	for u, h := range s.d.ByUsername {
		if h == handle && u != username {
			delete(s.d.ByUsername, u)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// Resolve looks up the handle currently on record for username ("@name" or
// bare "name").
func (s *UsernameStore) Resolve(username string) (handle string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	handle, ok = s.d.ByUsername[normalizeUsername(username)]
	return handle, ok
}

// DeleteOwner forgets every username that resolved to handle.
func (s *UsernameStore) DeleteOwner(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for u, h := range s.d.ByUsername {
		if h == handle {
			delete(s.d.ByUsername, u)
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}
