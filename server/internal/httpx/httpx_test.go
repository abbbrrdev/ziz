package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleStatic(t *testing.T) {
	e := NewEngine()
	Handle(e, "GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Body.String() != "ok" {
		t.Fatalf("got body %q", rec.Body.String())
	}
}

func TestHandleRootMarker(t *testing.T) {
	e := NewEngine()
	Handle(e, "GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("home"))
	})
	Handle(e, "GET /privacy", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("privacy"))
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Body.String() != "home" {
		t.Fatalf("GET / got body %q", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	e.ServeHTTP(rec2, httptest.NewRequest("GET", "/privacy", nil))
	if rec2.Body.String() != "privacy" {
		t.Fatalf("GET /privacy got body %q", rec2.Body.String())
	}
}

func TestHandleSingleParam(t *testing.T) {
	e := NewEngine()
	var got string
	Handle(e, "GET /i/{slug}", func(w http.ResponseWriter, r *http.Request) {
		got = r.PathValue("slug")
	})

	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/i/wedding-42", nil))
	if got != "wedding-42" {
		t.Fatalf("PathValue(slug) = %q, want wedding-42", got)
	}
}

func TestHandleMultipleParams(t *testing.T) {
	e := NewEngine()
	var slug, photoID string
	Handle(e, "GET /i/{slug}/p/{photoID}", func(w http.ResponseWriter, r *http.Request) {
		slug, photoID = r.PathValue("slug"), r.PathValue("photoID")
	})

	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/i/wedding-42/p/9", nil))
	if slug != "wedding-42" || photoID != "9" {
		t.Fatalf("got slug=%q photoID=%q", slug, photoID)
	}
}

func TestHandleTrailingWildcard(t *testing.T) {
	e := NewEngine()
	var got string
	Handle(e, "OPTIONS /v1/mobile/{path...}", func(w http.ResponseWriter, r *http.Request) {
		got = r.PathValue("path")
	})

	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("OPTIONS", "/v1/mobile/chats/42/messages", nil))
	if got != "chats/42/messages" {
		t.Fatalf("PathValue(path) = %q, want chats/42/messages (no leading slash)", got)
	}
}

func TestHandleMethodsAreDistinct(t *testing.T) {
	e := NewEngine()
	var hitGet, hitPost bool
	Handle(e, "GET /v1/mobile/chats", func(w http.ResponseWriter, r *http.Request) { hitGet = true })
	Handle(e, "POST /v1/mobile/chats", func(w http.ResponseWriter, r *http.Request) { hitPost = true })

	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/mobile/chats", nil))
	if hitGet || !hitPost {
		t.Fatalf("hitGet=%v hitPost=%v, want only POST", hitGet, hitPost)
	}
}

func TestHandleUnmatchedPathIs404(t *testing.T) {
	e := NewEngine()
	Handle(e, "GET /i/{slug}", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not run for unmatched path")
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest("GET", "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandlePanicsOnPatternWithoutMethod(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for pattern missing a method")
		}
	}()
	Handle(NewEngine(), "/no-method", func(w http.ResponseWriter, r *http.Request) {})
}

// EngineIsHTTPHandler documents, at compile time, the property the migration
// in internal/web etc. relies on: wrapping *gin.Engine in the existing
// middleware chain (which takes http.Handler) requires no changes there.
func TestEngineIsHTTPHandler(t *testing.T) {
	var _ http.Handler = NewEngine()
}
