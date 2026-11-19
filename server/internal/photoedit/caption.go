package photoedit

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// captionMaxChars bounds how much text one caption can carry — a photo
// caption, not a document; long text would simply overflow the bar.
const captionMaxChars = 200

// DrawCaption draws text over a photo with code, not a model (задача 38) —
// a vision/image model asked to render Cyrillic routinely mangles it. The
// text sits centered in a semi-opaque bar near the bottom, word-wrapped to
// the image's own width, using the bundled Go Regular font (full Cyrillic
// coverage, no external file or network call).
func DrawCaption(imageBytes []byte, text string) ([]byte, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, "", fmt.Errorf("не понял, какой текст написать на фото")
	}
	if r := []rune(text); len(r) > captionMaxChars {
		text = string(r[:captionMaxChars])
	}
	src, format, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return nil, "", fmt.Errorf("прочитать фото: %w", err)
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	size := float64(w) / 24
	if size < 18 {
		size = 18
	}
	if size > 64 {
		size = 64
	}
	face, err := captionFace(size)
	if err != nil {
		return nil, "", err
	}
	defer face.Close()

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)

	padding := int(size / 2)
	lines := wrapText(text, face, w-2*padding)
	lineHeight := face.Metrics().Height.Ceil()
	barHeight := lineHeight*len(lines) + 2*padding
	barTop := h - barHeight
	if barTop < 0 {
		barTop = 0
	}
	draw.Draw(dst, image.Rect(0, barTop, w, h), image.NewUniform(color.NRGBA{A: 170}), image.Point{}, draw.Over)

	d := &font.Drawer{Dst: dst, Src: image.NewUniform(color.White), Face: face}
	y := barTop + padding + face.Metrics().Ascent.Ceil()
	for _, line := range lines {
		lw := d.MeasureString(line).Ceil()
		x := (w - lw) / 2
		if x < padding {
			x = padding
		}
		d.Dot = fixed.P(x, y)
		d.DrawString(line)
		y += lineHeight
	}

	var out bytes.Buffer
	if format == "jpeg" {
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90}); err != nil {
			return nil, "", fmt.Errorf("сохранить фото: %w", err)
		}
		return out.Bytes(), "image/jpeg", nil
	}
	if err := png.Encode(&out, dst); err != nil {
		return nil, "", fmt.Errorf("сохранить фото: %w", err)
	}
	return out.Bytes(), "image/png", nil
}

func captionFace(size float64) (font.Face, error) {
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("шрифт надписи: %w", err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, fmt.Errorf("шрифт надписи: %w", err)
	}
	return face, nil
}

// wrapText greedily packs words onto lines no wider than maxWidthPx, same
// simple word-wrap as any text editor — a caption bar is a few words, not
// a paragraph, so this never needs to hyphenate mid-word.
func wrapText(text string, face font.Face, maxWidthPx int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, word := range words[1:] {
		candidate := cur + " " + word
		if font.MeasureString(face, candidate).Ceil() > maxWidthPx && cur != "" {
			lines = append(lines, cur)
			cur = word
			continue
		}
		cur = candidate
	}
	return append(lines, cur)
}
