// Package imagegen generates raster images (currently: sticker art) behind
// a provider interface, so the concrete service (OpenAI today; fal.ai,
// Replicate or Google Imagen later) is a one-flag swap — see
// ZIZ_IMAGE_PROVIDER and docs/architecture/stickers.md.
package imagegen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// StickerSize is the final pixel size Telegram and WhatsApp both require for
// a static sticker (one side exactly 512px, square in Ziz's case).
const StickerSize = 512

// Request describes one image to generate. Background defaults to
// "transparent" when empty — every current caller wants sticker art, which
// is always meant to sit on a transparent canvas.
type Request struct {
	Prompt     string
	Background string // "transparent" | "opaque" | "auto", default "transparent"
}

// Image is a generated PNG and its pixel dimensions, kept only in memory —
// callers persist it (or not) however their channel needs.
type Image struct {
	PNG    []byte
	Width  int
	Height int
}

// Provider is the seam every image backend implements. A nil Provider means
// the feature using it is unconfigured; callers check that themselves (same
// convention as agent.LLM/speech.Client).
type Provider interface {
	Generate(ctx context.Context, req Request) (Image, error)
}

// ToSticker downscales a square PNG to StickerSize×StickerSize using a box
// filter (average of each source block), preserving the alpha channel. It
// only handles exact integer downscale factors — the one shape every current
// provider call produces (1024×1024) — and errors otherwise rather than
// silently distorting the image.
func ToSticker(png []byte) ([]byte, error) {
	img, err := decodePNG(png)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w != h {
		return nil, fmt.Errorf("imagegen: expected a square image, got %dx%d", w, h)
	}
	if w == StickerSize {
		return png, nil
	}
	if w < StickerSize || w%StickerSize != 0 {
		return nil, fmt.Errorf("imagegen: %dx%d does not downscale evenly to %d", w, h, StickerSize)
	}
	factor := w / StickerSize
	out := image.NewNRGBA(image.Rect(0, 0, StickerSize, StickerSize))
	for y := range StickerSize {
		for x := range StickerSize {
			out.Set(x, y, averageBlock(img, b.Min.X+x*factor, b.Min.Y+y*factor, factor))
		}
	}
	return encodePNG(out)
}

// averageBlock returns the straight (non-premultiplied) average of an
// factor×factor source block starting at (x0, y0).
func averageBlock(img image.Image, x0, y0, factor int) color.NRGBA {
	var r, g, b, a int
	n := factor * factor
	for y := y0; y < y0+factor; y++ {
		for x := x0; x < x0+factor; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			r += int(c.R)
			g += int(c.G)
			b += int(c.B)
			a += int(c.A)
		}
	}
	return color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n)}
}

func decodePNG(b []byte) (image.Image, error) {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("imagegen: decode png: %w", err)
	}
	return img, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("imagegen: encode png: %w", err)
	}
	return buf.Bytes(), nil
}

// ErrUnsupported is what a nil Provider returns — e.g. ZIZ_STICKERS=on
// without OPENAI_API_KEY configured for ZIZ_IMAGE_PROVIDER=openai.
var ErrUnsupported = errors.New("генерация картинок сейчас не настроена")
