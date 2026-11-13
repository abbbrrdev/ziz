package app

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/web"
)

// Review item 11: registerSitesRoutes must wire Service.SetQRNotify so a
// freshly created site's QR actually reaches a Telegram owner as a photo
// message, not a pasted link.
func TestRegisterSitesRoutesSendsQRPhotoToTelegramOwner(t *testing.T) {
	var sawPhoto bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendPhoto") {
			_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err == nil {
				mr := multipart.NewReader(r.Body, params["boundary"])
				for {
					part, err := mr.NextPart()
					if err != nil {
						break
					}
					if part.FormName() == "photo" {
						if b, _ := io.ReadAll(part); len(b) > 0 {
							sawPhoto = true
						}
					}
				}
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tg := telegram.New("TOKEN", log)
	tg.BaseURL = srv.URL

	store, err := sites.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := sites.NewService(store, nil, "https://ziz.example.kz")
	a := &app{log: log, web: web.New("", log), sites: svc}
	a.registerSitesRoutes(router{tg: tg})

	if _, err := svc.Create(context.Background(), "tg:42", "event", "текст"); err != nil {
		t.Fatal(err)
	}
	if !sawPhoto {
		t.Fatal("site creation did not send a QR photo to the Telegram owner")
	}
}

// Regression: net/http's ServeMux rejects a wildcard segment that carries a
// literal suffix ("{photoID}.jpg" is invalid — the wildcard must be the
// whole segment), which made registerSitesRoutes panic at startup whenever
// ZIZ_SITES=on. This exercises the real registered route end to end.
func TestPhotoRouteServesThroughRealMux(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := sites.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := sites.NewService(store, nil, "https://ziz.example.kz")
	result, err := svc.Create(context.Background(), "tg:1", "event", "текст")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{log: log, web: web.New("", log), sites: svc}
	a.registerSitesRoutes(router{})

	req := httptest.NewRequest(http.MethodGet, "/i/"+result.Site.Slug+"/p/doesnotexist.jpg", nil)
	rec := httptest.NewRecorder()
	a.web.Handler().ServeHTTP(rec, req) // must not panic on registration or routing
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for an unknown photo id", rec.Code)
	}
}

// WhatsApp/iMessage owners have no photo-send capability today; the QR must
// be skipped for them rather than falling back to a pasted link.
func TestSendSiteQRSkipsOwnersWithoutPhotoCapability(t *testing.T) {
	sendSiteQR(context.Background(), router{}, "wa:1@g.us", []byte("not-a-real-png-but-irrelevant-here"))
	sendSiteQR(context.Background(), router{}, "+15550001111", []byte("irrelevant"))
	// No panic and no attempted send is the whole contract here; there is no
	// channel to assert delivery on since none exists yet for these owners.
}
