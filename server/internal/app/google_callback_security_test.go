package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/web"
	"io"
	"log/slog"
)

func TestGoogleCallbackDoesNotExposeProviderErrors(t *testing.T) {
	a, svc, _ := newGoogleCallbackTestApp(t)
	marker := `<img src=x onerror=alert(1)>PROVIDER_SECRET`
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure", "error_description": marker})
	}))
	defer provider.Close()
	svc.TokenEndpoint = provider.URL
	state := callbackState(t, svc, "tg:1", []string{google.ScopeCalendarEvents})
	server := web.New("", slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.Handle("GET /oauth/google/callback", func(w http.ResponseWriter, r *http.Request) { a.handleGoogleCallback(w, r, nil) })
	cases := []struct {
		name   string
		query  url.Values
		status int
	}{
		{"query", url.Values{"error": {marker}}, http.StatusOK},
		{"token", url.Values{"code": {"code"}, "state": {state}}, http.StatusBadRequest},
		{"expired", url.Values{"code": {"code"}, "state": {"unknown"}}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth/google/callback?"+tc.query.Encode(), nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d", rec.Code)
			}
			if strings.Contains(rec.Body.String(), "PROVIDER_SECRET") || strings.Contains(rec.Body.String(), "<img") {
				t.Fatalf("provider error leaked into HTML: %s", rec.Body.String())
			}
			if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
				t.Fatalf("CSP = %q", csp)
			}
		})
	}
}
