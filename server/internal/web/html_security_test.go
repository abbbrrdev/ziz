package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMessageEscapesAllFields(t *testing.T) {
	rec := httptest.NewRecorder()
	bad := `<img src=x onerror=alert(1)>`
	WriteMessage(rec, http.StatusBadRequest, bad, bad, bad)
	if strings.Contains(rec.Body.String(), "<img") || !strings.Contains(rec.Body.String(), "&lt;img") {
		t.Fatalf("unsafe HTML: %s", rec.Body.String())
	}
}

func TestPublicPagesHaveCSPAndCustomPolicyIsPreserved(t *testing.T) {
	s := testServer()
	s.Handle("GET /custom", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", "script-src 'self'")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("ok"))
	})
	for _, path := range []string{"/", "/privacy", "/missing", "/custom"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			got := rec.Header().Get("Content-Security-Policy")
			if path == "/custom" {
				if got != "script-src 'self'" {
					t.Fatalf("custom CSP = %q", got)
				}
				return
			}
			if got != defaultCSP {
				t.Fatalf("CSP = %q", got)
			}
		})
	}
}
