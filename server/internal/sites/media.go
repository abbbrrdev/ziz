package sites

import (
	"bytes"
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

func siteContentForRender(site Site) templates.SiteContent {
	content := cloneContent(site.Content)
	for i := range content.Photos {
		content.Photos[i].URL = "/i/" + site.Slug + "/p/" + content.Photos[i].URL + ".jpg"
	}
	return content
}
