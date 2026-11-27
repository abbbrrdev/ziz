package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/web"
)

func TestHealthDetailsOnlyOnDedicatedHandler(t *testing.T) {
	expected := healthDetails{Telegram: sessionDetails{Enabled: true}, Backup: backupDetails{Result: "unknown"}}
	h := detailsHandler(func() healthDetails { return expected })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz/details", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("details status %d", rec.Code)
	}
	var got healthDetails
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Telegram.Enabled || got.Backup.Result != "unknown" {
		t.Fatalf("details: %+v, %v", got, err)
	}
	if !strings.Contains(rec.Body.String(), `"last_success":null`) {
		t.Fatalf("missing unknown timestamp: %s", rec.Body.String())
	}
	public := web.New("", slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec = httptest.NewRecorder()
	public.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz/details", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public details status %d", rec.Code)
	}
}
