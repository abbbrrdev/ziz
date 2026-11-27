package app

import (
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/shortlink"
	"github.com/rauan/ziz/internal/web"
)

// TestShortenThenRedirect is the end-to-end check for bug 6's shortlink
// mechanism: a.Shorten produces a /l/<id> link, and handleShortlink
// redirects it to the exact long map URL that was shortened.
func TestShortenThenRedirect(t *testing.T) {
	links, err := shortlink.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{shortlinks: links, web: web.New("", nil)}

	long := "https://2gis.kz/geo/71.446,51.1801"
	short, err := a.Shorten(long)
	if err != nil {
		t.Fatal(err)
	}
	if short == "" || short == long {
		t.Fatalf("Shorten returned %q", short)
	}

	id := short[len("/l/"):]
	req := httptest.NewRequest("GET", short, nil)
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	a.handleShortlink(rr, req)
	if rr.Code != 302 || rr.Header().Get("Location") != long {
		t.Fatalf("redirect = %d %q, want 302 to %q", rr.Code, rr.Header().Get("Location"), long)
	}
}

func TestHandleShortlinkUnknownIDNotFound(t *testing.T) {
	links, err := shortlink.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{shortlinks: links, web: web.New("", nil)}
	req := httptest.NewRequest("GET", "/l/nope", nil)
	req.SetPathValue("id", "nope")
	rr := httptest.NewRecorder()
	a.handleShortlink(rr, req)
	if rr.Code != 404 {
		t.Fatalf("code = %d, want 404", rr.Code)
	}
}
