package imagegen

import (
	"image"
	"image/color"
	"testing"
)

func TestToStickerDownscales(t *testing.T) {
	src := solidPNG(t, 1024, color.NRGBA{R: 100, G: 150, B: 200, A: 128})
	out, err := ToSticker(src)
	if err != nil {
		t.Fatal(err)
	}
	img, err := decodePNG(out)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != StickerSize || b.Dy() != StickerSize {
		t.Fatalf("got %dx%d, want %dx%d", b.Dx(), b.Dy(), StickerSize, StickerSize)
	}
	got := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
	want := color.NRGBA{R: 100, G: 150, B: 200, A: 128}
	if got != want {
		t.Errorf("pixel = %+v, want %+v", got, want)
	}
}

func TestToStickerAlreadyCorrectSize(t *testing.T) {
	src := solidPNG(t, StickerSize, color.NRGBA{R: 1, G: 2, B: 3, A: 4})
	out, err := ToSticker(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(src) {
		t.Error("expected the same bytes back when already sticker-sized")
	}
}

func TestToStickerRejectsNonSquare(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 512))
	png, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ToSticker(png); err == nil {
		t.Error("expected an error for a non-square image")
	}
}

func TestToStickerRejectsUnevenDownscale(t *testing.T) {
	src := solidPNG(t, 1000, color.NRGBA{A: 255})
	if _, err := ToSticker(src); err == nil {
		t.Error("expected an error for a size that doesn't divide evenly into 512")
	}
}
