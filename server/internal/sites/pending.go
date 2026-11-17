package sites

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

	"github.com/rauan/ziz/internal/sites/templates"
)

const (
	pendingPhotoTTL          = 24 * time.Hour
	pendingPhotoAttachWindow = 30 * time.Minute
	maxPendingPhotos         = 30
)

type pendingPhotoFile struct {
	id   string
	path string
	mod  time.Time
}

// RememberPhoto accepts a photo only from the existing messenger ingress.
// Its re-encoded JPEG is durable for one day, so an upload stays available if
// Ziz restarts before the person asks to add it to a site.
func (s *Service) RememberPhoto(owner string, raw []byte, mime string) (string, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return "", errors.New("неизвестный владелец фото")
	}
	data, err := normalizeSitePhoto(raw, mime)
	if err != nil {
		return "", err
	}

	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	now := s.now()
	if err := s.cleanPendingLocked(now); err != nil {
		return "", err
	}
	pending, err := s.pendingPhotosLocked(owner)
	if err != nil {
		return "", err
	}
	if len(pending) >= maxPendingPhotos {
		return "", fmt.Errorf("можно ожидать не больше %d фото для мини-сайтов", maxPendingPhotos)
	}
	id, err := randomSitePhotoID()
	if err != nil {
		return "", err
	}
	if err := writePendingPhoto(s.pendingPath(owner, id), data); err != nil {
		return "", err
	}
	return id, nil
}

func randomSitePhotoID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "photo_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Service) pendingRoot() string { return filepath.Join(s.store.mediaDir, "pending") }

// Keep phone numbers and messenger JIDs out of directory names. This remains
// deterministic, so a person's uploads are still isolated in one folder.
func (s *Service) pendingOwnerDir(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	return filepath.Join(s.pendingRoot(), base64.RawURLEncoding.EncodeToString(sum[:]))
}

func (s *Service) pendingPath(owner, id string) string {
	return filepath.Join(s.pendingOwnerDir(owner), id+".jpg")
}

// DeletePendingPhotos erases unclaimed site uploads for one owner.
func (s *Service) DeletePendingPhotos(owner string) error {
	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	return os.RemoveAll(s.pendingOwnerDir(owner))
}

func writePendingPhoto(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".photo-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func (s *Service) pendingPhotosLocked(owner string) ([]pendingPhotoFile, error) {
	dir := s.pendingOwnerDir(owner)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]pendingPhotoFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".jpg" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".jpg")
		if !isPhotoID(id) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, pendingPhotoFile{id: id, path: filepath.Join(dir, entry.Name()), mod: info.ModTime()})
	}
	// A bare "добавь фото" preserves the order in which photos arrived.
	// ID breaks the (rare) equal-mtime tie deterministically.
	sort.Slice(out, func(i, j int) bool {
		if out[i].mod.Equal(out[j].mod) {
			return out[i].id < out[j].id
		}
		return out[i].mod.Before(out[j].mod)
	})
	return out, nil
}

// cleanPendingLocked removes expired uploads at startup and before every
// pending-photo operation. Failures are returned to an uploader rather than
// silently accumulating private data forever.
func (s *Service) cleanPendingLocked(now time.Time) error {
	root := s.pendingRoot()
	owners, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	deadline := now.Add(-pendingPhotoTTL)
	for _, owner := range owners {
		if !owner.IsDir() {
			continue
		}
		dir := filepath.Join(root, owner.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".jpg" {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.ModTime().After(deadline) {
				if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		}
		_ = os.Remove(dir) // only removes the directory when it became empty
	}
	return nil
}

func (s *Service) attachPhotos(site Site, content templates.SiteContent, source string) (templates.SiteContent, int, error) {
	ids := photoToken.FindAllString(source, -1)
	autoAttach := len(ids) == 0 && wantsPendingSitePhoto(source)
	if len(ids) == 0 && !autoAttach {
		return content, 0, nil
	}
	content.Photos = cleanPhotos(content.Photos)
	seen := make(map[string]bool, len(content.Photos))
	for _, photo := range content.Photos {
		seen[photo.URL] = true
	}

	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	now := s.now()
	if err := s.cleanPendingLocked(now); err != nil {
		return content, 0, err
	}
	pending, err := s.pendingPhotosLocked(site.Owner)
	if err != nil {
		return content, 0, err
	}
	if autoAttach {
		limit := maxSitePhotos - len(content.Photos)
		deadline := now.Add(-pendingPhotoAttachWindow)
		ids = make([]string, 0, limit)
		if limit > 0 {
			for _, photo := range pending {
				if photo.mod.Before(deadline) {
					continue
				}
				ids = append(ids, photo.id)
				if len(ids) == limit {
					break
				}
			}
		}
	}
	paths := make(map[string]string, len(pending))
	for _, photo := range pending {
		paths[photo.id] = photo.path
	}
	added := 0
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if len(content.Photos) == maxSitePhotos {
			return content, added, fmt.Errorf("на сайте может быть не больше %d фото", maxSitePhotos)
		}
		path, ok := paths[id]
		if !ok {
			continue // A model can only claim this owner's still-pending uploads.
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return content, added, err
		}
		if err := s.store.WritePhoto(site.ID, id, data); err != nil {
			return content, added, err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return content, added, err
		}
		content.Photos = append(content.Photos, templates.Photo{URL: id})
		seen[id] = true
		added++
	}
	return content, added, nil
}

func wantsPendingSitePhoto(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "фото") || strings.Contains(text, "фотограф") ||
		strings.Contains(text, "изображени") || strings.Contains(text, "картинк") ||
		strings.Contains(text, "галере")
}
