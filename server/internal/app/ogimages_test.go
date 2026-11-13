package app

import (
	"bytes"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/web"
)

func TestHandleOGImageServesEachProviderWithHeaders(t *testing.T) {
	a := &app{web: web.New("https://ziz.example", slog.New(slog.NewTextHandler(io.Discard, nil)))}
	a.web.Handle("GET /og/{name}", a.handleOGImage)
	srv := httptest.NewServer(a.web.Handler()) // through the real middleware chain, so nosniff etc. are genuinely set
	defer srv.Close()

	for _, name := range []string{"google", "github", "mcp", "bank"} {
		resp, err := http.Get(srv.URL + "/og/" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		body := new(bytes.Buffer)
		if _, err := body.ReadFrom(resp.Body); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", name, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
			t.Fatalf("%s: Content-Type = %q", name, ct)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("%s: Cache-Control = %q", name, cc)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", name)
		}
		img, err := png.Decode(bytes.NewReader(body.Bytes()))
		if err != nil {
			t.Fatalf("%s: not a valid PNG: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
			t.Fatalf("%s: size %dx%d, want 1200x630", name, b.Dx(), b.Dy())
		}
	}
}

func TestHandleOGImageUnknownNameIs404(t *testing.T) {
	a := &app{web: web.New("https://ziz.example", slog.New(slog.NewTextHandler(io.Discard, nil)))}
	a.web.Handle("GET /og/{name}", a.handleOGImage)
	srv := httptest.NewServer(a.web.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/og/does-not-exist.png")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}
