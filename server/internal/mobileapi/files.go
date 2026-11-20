package mobileapi

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// FileTTL is how long a captured photo/sticker/document stays downloadable
// through its signed URL (docs/tasks/48-mobile-api.md point 4: "по
// подписанной временной ссылке с того же сервера, 1 час").
const FileTTL = time.Hour

type storedFile struct {
	data     []byte
	mime     string
	filename string
	expires  time.Time
}

// FileStore holds outgoing images and documents just long enough for the
// mobile app to fetch them once over HTTPS. It is intentionally in-memory —
// a restart loses nothing a person can't just ask Ziz for again — and self-
// prunes on every Put, so it needs no background goroutine.
type FileStore struct {
	mu    sync.Mutex
	now   func() time.Time
	items map[string]storedFile
}

func NewFileStore() *FileStore {
	return &FileStore{now: time.Now, items: map[string]storedFile{}}
}

// Put stores data and returns an opaque token; combine with the mobile
// route's base URL to build the signed link (app.web.URL("/v1/mobile/files/" + token)).
func (s *FileStore) Put(data []byte, mime, filename string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	s.items[token] = storedFile{data: data, mime: mime, filename: filename, expires: s.now().Add(FileTTL)}
	return token, nil
}

// Get returns an unexpired file by token.
func (s *FileStore) Get(token string) (data []byte, mime, filename string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, found := s.items[token]
	if !found || s.now().After(f.expires) {
		return nil, "", "", false
	}
	return f.data, f.mime, f.filename, true
}

func (s *FileStore) pruneLocked() {
	now := s.now()
	for token, f := range s.items {
		if now.After(f.expires) {
			delete(s.items, token)
		}
	}
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
