package photo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func jpegImage(t *testing.T, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.Set(x, y, color.RGBA{R: 200, G: uint8(x), B: uint8(y), A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestNormalizeShrinksAndDoesNotKeepSource(t *testing.T) {
	out, err := Normalize(Input{Bytes: jpegImage(t, 2400, 1200), MIME: "image/jpeg", Caption: " чек "})
	if err != nil {
		t.Fatal(err)
	}
	conf, _, err := image.DecodeConfig(bytes.NewReader(out.Bytes))
	if err != nil || conf.Width != 1024 || conf.Height != 512 || out.MIME != "image/jpeg" || out.Caption != "чек" {
		t.Fatalf("out=%+v conf=%+v err=%v", out, conf, err)
	}
}

func TestClassificationRedactsSensitiveDocument(t *testing.T) {
	c := Classification{Kind: Document, Confidence: .9, Extracted: Extracted{Summary: "ИИН 900101123456", Title: "договор"}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if !c.Extracted.HasSensitive || c.Extracted.Title != "" || c.Extracted.Summary == "" {
		t.Fatalf("classification=%+v", c)
	}
}

func TestClassificationRedactsSensitiveValueOutsideSummary(t *testing.T) {
	c := Classification{Kind: Poster, Confidence: .9, Extracted: Extracted{Title: "код 900101123456", Summary: "афиша"}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if !c.Extracted.HasSensitive || c.Extracted.Title != "" {
		t.Fatalf("classification=%+v", c)
	}
}

func TestProductClassificationKeepsOnlyVisibleDescription(t *testing.T) {
	c := Classification{Kind: Product, Confidence: .9, Extracted: Extracted{Product: ProductDescription{
		Type: "  кроссовки  ", Color: " белые ", Material: " кожа ", Features: []string{"толстая подошва"},
	}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := c.Extracted.Product; got.Type != "кроссовки" || got.Brand != "" || len(got.Features) != 1 {
		t.Fatalf("product=%#v", got)
	}
}
