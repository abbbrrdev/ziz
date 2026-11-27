package docstore

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/photo"
)

// Pending photos are the same "already sent, claim by id" idea as
// internal/sites' pending photos (see docs/architecture/sites.md) but kept
// independent — a pptx "image" slide is not a mini-site, and decoupling
// avoids a cross-feature dependency for one optional layout.
const (
	pendingPhotoTTL  = 24 * time.Hour
	maxPendingPhotos = 20
)

// PendingPhoto is what doc_photos reports to the model — just enough to let
// it pick an id without ever seeing the image bytes.
type PendingPhoto struct {
	ID         string    `json:"id"`
	ReceivedAt time.Time `json:"received_at"`
}

// RememberPhoto accepts a photo the person already sent in chat, normalizes
// it the same way internal/photo does for vision calls, and holds it for
// pptx's "image" layout to reference by id within 24 hours.
func (s *Store) RememberPhoto(owner string, raw []byte, mime string) (string, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return "", errors.New("неизвестный владелец фото")
	}
	norm, err := photo.Normalize(photo.Input{Bytes: raw, MIME: mime})
	if err != nil {
		return "", err
	}

	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	now := s.now()
	if err := s.cleanPendingPhotosLocked(now); err != nil {
		return "", err
	}
	pending, err := s.listPendingPhotosLocked(owner)
	if err != nil {
		return "", err
	}
	if len(pending) >= maxPendingPhotos {
		return "", fmt.Errorf("можно ожидать не больше %d фото для документов — подожди, пока старые устареют (24 часа), или используй уже присланные", maxPendingPhotos)
	}
	id, err := randomPhotoID()
	if err != nil {
		return "", err
	}
	path := s.pendingPhotoPath(owner, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := crypt.SaveBytes(path, s.key, "docstore-photo", norm.Bytes); err != nil {
		return "", err
	}
	// Stamp the file with our own clock, not the OS's: TTL cleanup compares
	// against mtime, and tests inject s.now independently of wall time.
	if err := os.Chtimes(path, now, now); err != nil {
		return "", err
	}
	return id, nil
}

// ListPendingPhotos reports an owner's recent photos, newest first, for the
// doc_photos tool.
func (s *Store) ListPendingPhotos(owner string) ([]PendingPhoto, error) {
	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	if err := s.cleanPendingPhotosLocked(s.now()); err != nil {
		return nil, err
	}
	return s.listPendingPhotosLocked(owner)
}

// ResolvePhotos reads every referenced pending photo's bytes, erroring with
// the first missing/expired id by name (never a silent empty slide).
func (s *Store) ResolvePhotos(owner string, ids []string) (map[string][]byte, error) {
	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	if err := s.cleanPendingPhotosLocked(s.now()); err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, id := range ids {
		if id == "" || out[id] != nil {
			continue
		}
		backupDir := crypt.PreEncryptBackupDir(s.dir, time.Now())
		data, _, err := crypt.LoadOrMigrateBytes(s.pendingPhotoPath(owner, id), s.key, "docstore-photo", backupDir, func([]byte) bool { return true })
		if err != nil || data == nil {
			return nil, fmt.Errorf("фото %q не найдено среди недавно присланных (доступно 24 часа) — пришли его заново", id)
		}
		out[id] = data
	}
	return out, nil
}

func (s *Store) listPendingPhotosLocked(owner string) ([]PendingPhoto, error) {
	dir := s.pendingPhotoOwnerDir(owner)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]PendingPhoto, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jpg") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, PendingPhoto{ID: strings.TrimSuffix(e.Name(), ".jpg"), ReceivedAt: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReceivedAt.After(out[j].ReceivedAt) })
	return out, nil
}

func (s *Store) cleanPendingPhotosLocked(now time.Time) error {
	root := s.pendingPhotoRoot()
	ownerDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, od := range ownerDirs {
		if !od.IsDir() {
			continue
		}
		dir := filepath.Join(root, od.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			info, err := f.Info()
			if err != nil {
				continue
			}
			if now.Sub(info.ModTime()) > pendingPhotoTTL {
				_ = os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
	return nil
}

func randomPhotoID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Store) pendingPhotoRoot() string { return filepath.Join(s.dir, "docs", "pending-photos") }

// Hashing the owner handle keeps phone numbers/JIDs out of directory names
// — same reasoning as internal/sites' pendingOwnerDir.
func (s *Store) pendingPhotoOwnerDir(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	return filepath.Join(s.pendingPhotoRoot(), base64.RawURLEncoding.EncodeToString(sum[:]))
}

func (s *Store) pendingPhotoPath(owner, id string) string {
	return filepath.Join(s.pendingPhotoOwnerDir(owner), id+".jpg")
}

// DeletePendingPhotos erases unclaimed document images for one owner.
func (s *Store) DeletePendingPhotos(owner string) error {
	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	return os.RemoveAll(s.pendingPhotoOwnerDir(owner))
}
