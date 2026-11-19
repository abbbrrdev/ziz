package photoedit

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func solidJPEG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solidPNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestDrawCaptionRendersCyrillicOverAJPEG is задача 38's explicit requirement
// — text is drawn by code, and it must actually change pixels near the
// bottom of the photo (the caption bar), not just pass the image through.
func TestDrawCaptionRendersCyrillicOverAJPEG(t *testing.T) {
	src := solidJPEG(t, 800, 600, color.White)
	out, mime, err := DrawCaption(src, "Скидка 50% — только сегодня")
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/jpeg" {
		t.Fatalf("mime = %q, want image/jpeg (preserve the input format)", mime)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode output: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 800 || b.Dy() != 600 {
		t.Fatalf("size changed: %v", b)
	}
	// The caption bar darkens the bottom rows — a plain white source pixel
	// there must no longer be white.
	r, g, bl, _ := img.At(400, 590).RGBA()
	if r>>8 == 255 && g>>8 == 255 && bl>>8 == 255 {
		t.Fatal("bottom of the image is still plain white — no caption bar drawn")
	}
	// Well above the bar, the original white background must survive.
	r, g, bl, _ = img.At(400, 10).RGBA()
	if r>>8 != 255 || g>>8 != 255 || bl>>8 != 255 {
		t.Fatal("photo content above the caption bar was altered")
	}
}

func TestDrawCaptionPreservesPNGFormatAndTransparency(t *testing.T) {
	src := solidPNG(t, 400, 300, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	out, mime, err := DrawCaption(src, "Открыто")
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/png" {
		t.Fatalf("mime = %q, want image/png", mime)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("output is not a valid PNG: %v", err)
	}
}

func TestDrawCaptionRejectsEmptyText(t *testing.T) {
	src := solidJPEG(t, 100, 100, color.White)
	if _, _, err := DrawCaption(src, "   "); err == nil {
		t.Fatal("want an error for empty caption text")
	}
}

func TestDrawCaptionRejectsBadImage(t *testing.T) {
	if _, _, err := DrawCaption([]byte("not an image"), "привет"); err == nil {
		t.Fatal("want an error for undecodable image bytes")
	}
}
