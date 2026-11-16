package ogimage

import (
	"bytes"
	"image/png"
	"testing"
)

const maxAssetBytes = 60 * 1024

func TestEmbeddedAssetsAreValidAndWithinBudget(t *testing.T) {
	for _, provider := range []string{"google", "github", "mcp", "bank", "helper-meal", "helper-gym", "helper-focus", "helper-custom", "doc-xlsx", "doc-docx", "doc-pptx"} {
		b, ok := Asset(provider)
		if !ok {
			t.Fatalf("%s: Asset not found", provider)
		}
		if len(b) == 0 || len(b) > maxAssetBytes {
			t.Fatalf("%s: size = %d bytes, want 1..%d", provider, len(b), maxAssetBytes)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: not a valid PNG: %v", provider, err)
		}
		bounds := img.Bounds()
		if bounds.Dx() != Width || bounds.Dy() != Height {
			t.Fatalf("%s: size = %dx%d, want %dx%d", provider, bounds.Dx(), bounds.Dy(), Width, Height)
		}
	}
}

func TestAssetUnknownProvider(t *testing.T) {
	if _, ok := Asset("does-not-exist"); ok {
		t.Fatal("unknown provider should not resolve to an asset")
	}
}
