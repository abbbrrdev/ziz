package sites

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/sites/templates"
)

const (
	maxSitePhotoBytes = 10 << 20
	maxSitePhotoSide  = 1600
	maxSitePhotos     = 15
)

// The trailing boundary is deliberately omitted: Go's \b is defined against
// \w ([0-9A-Za-z_]), so a generated id ending in "-" (valid in this charset,
// common in base64 URL-safe output) would make a trailing \b fail to match
// and silently truncate the captured id by one character. The character
// class itself already stops the match at the first non-id character, which
// is all that's needed since a real id is always embedded delimited
// ("[Фото для мини-сайта: photo_xxx]" — never glued to more id characters).
var photoToken = regexp.MustCompile(`\bphoto_[A-Za-z0-9_-]{8,64}`)

type pendingPhoto struct {
	owner   string
	data    []byte
	expires time.Time
}

// RememberPhoto accepts a photo only from the existing messenger ingress.
// The original file remains in memory, while this JPEG has no EXIF/GPS and is
// written to disk only if the person uses it on a site.
func (s *Service) RememberPhoto(owner string, raw []byte, mime string) (string, error) {
	if strings.TrimSpace(owner) == "" {
		return "", errors.New("неизвестный владелец фото")
	}
	data, err := normalizeSitePhoto(raw, mime)
	if err != nil {
		return "", err
	}
	id, err := randomSitePhotoID()
	if err != nil {
		return "", err
	}
	s.photosMu.Lock()
	s.forgetPhotosLocked(s.now())
	s.photos[id] = pendingPhoto{owner: owner, data: data, expires: s.now().Add(30 * time.Minute)}
	s.photosMu.Unlock()
	return id, nil
}

func randomSitePhotoID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "photo_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func isPhotoID(id string) bool { return photoToken.MatchString(id) && photoToken.FindString(id) == id }

func normalizeSitePhoto(raw []byte, mime string) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("пустое изображение")
	}
	if len(raw) > maxSitePhotoBytes {
		return nil, errors.New("файл изображения больше 10 МБ")
	}
	declared := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	if declared != "image/jpeg" && declared != "image/png" && declared != "" {
		return nil, errors.New("поддерживаются JPEG и PNG")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, errors.New("поддерживаются JPEG и PNG")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 30_000_000/config.Height {
		return nil, errors.New("слишком большое изображение")
	}
	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, errors.New("не удалось прочитать изображение")
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w > maxSitePhotoSide || h > maxSitePhotoSide {
		scale := math.Min(float64(maxSitePhotoSide)/float64(w), float64(maxSitePhotoSide)/float64(h))
		w, h = max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
		src = resizeSitePhoto(src, w, h)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, src, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf("перекодировать изображение: %w", err)
	}
	return out.Bytes(), nil
}

func resizeSitePhoto(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := b.Min.Y + y*b.Dy()/h
		for x := range w {
			sx := b.Min.X + x*b.Dx()/w
			dst.Set(x, y, color.RGBAModel.Convert(src.At(sx, sy)))
		}
	}
	return dst
}

func (s *Service) attachPhotos(site Site, content templates.SiteContent, source string) (templates.SiteContent, error) {
	ids := photoToken.FindAllString(source, -1)
	if len(ids) == 0 {
		return content, nil
	}
	content.Photos = cleanPhotos(content.Photos)
	seen := make(map[string]bool, len(content.Photos))
	for _, photo := range content.Photos {
		seen[photo.URL] = true
	}
	s.photosMu.Lock()
	defer s.photosMu.Unlock()
	s.forgetPhotosLocked(s.now())
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if len(content.Photos) == maxSitePhotos {
			return content, fmt.Errorf("на сайте может быть не больше %d фото", maxSitePhotos)
		}
		photo, ok := s.photos[id]
		if !ok || photo.owner != site.Owner {
			continue // Models may only reference ids received with this user's chat upload.
		}
		if err := s.store.WritePhoto(site.ID, id, photo.data); err != nil {
			return content, err
		}
		content.Photos = append(content.Photos, templates.Photo{URL: id})
		seen[id] = true
		delete(s.photos, id)
	}
	return content, nil
}

func (s *Service) forgetPhotosLocked(now time.Time) {
	for id, photo := range s.photos {
		if !photo.expires.After(now) {
			delete(s.photos, id)
		}
	}
}

func siteContentForRender(site Site) templates.SiteContent {
	content := cloneContent(site.Content)
	for i := range content.Photos {
		content.Photos[i].URL = "/i/" + site.Slug + "/p/" + content.Photos[i].URL + ".jpg"
	}
	return content
}
