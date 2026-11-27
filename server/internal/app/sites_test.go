package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/web"
)

// Review item 11: registerSitesRoutes must wire Service.SetQRNotify so a
// freshly created site's QR actually reaches a Telegram owner as a photo
// message, not a pasted link.
func TestRegisterSitesRoutesSendsQRPhotoToTelegramOwner(t *testing.T) {
	var sawPhoto bool
	var sawProgress bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			sawProgress = true
		}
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

	store, err := sites.Open(t.TempDir(), testKey)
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
	if !sawProgress {
		t.Fatal("site creation did not send its progress message before filling")
	}
}

// Regression: net/http's ServeMux rejects a wildcard segment that carries a
// literal suffix ("{photoID}.jpg" is invalid — the wildcard must be the
// whole segment), which made registerSitesRoutes panic at startup whenever
// ZIZ_SITES=on. This exercises the real registered route end to end.
func TestPhotoRouteServesThroughRealMux(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := sites.Open(t.TempDir(), testKey)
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

func TestSendSiteQRSendsToIMessageRelay(t *testing.T) {
	const token = "12345678901234567890123456789012"
	hub := imessage.NewRelayHub(sha256.Sum256([]byte(token)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	want := []byte("png")
	sendSiteQR(context.Background(), router{im: hub}, "+15550001111", want)
	req := httptest.NewRequest(http.MethodPost, "/imessage/poll", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	hub.Handler().ServeHTTP(rec, req)
	var got struct {
		Message *imessage.Delivery `json:"message"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || got.Message == nil || string(got.Message.Photo) != string(want) {
		t.Fatalf("QR delivery = %#v, %v", got.Message, err)
	}
}

func TestSendSiteQRSendsToWhatsAppPhotoPlugin(t *testing.T) {
	plugin := &fakePhotoChannel{}
	want := []byte("qr-png")
	sendSiteQR(context.Background(), router{plugins: []Channel{plugin}}, "wa:1@s.whatsapp.net", want)
	if string(plugin.image) != string(want) || plugin.caption != "QR-код вашего сайта" || plugin.to != "wa:1@s.whatsapp.net" {
		t.Fatalf("WhatsApp QR = %#v", plugin)
	}
}

type fakePhotoChannel struct {
	to, caption string
	image       []byte
}

func (*fakePhotoChannel) Name() string                                          { return "whatsapp" }
func (*fakePhotoChannel) Prefix() string                                        { return "wa:" }
func (*fakePhotoChannel) Start(context.Context, Host) error                     { return nil }
func (*fakePhotoChannel) Send(context.Context, string, string) error            { return nil }
func (*fakePhotoChannel) Typing(context.Context, string)                        {}
func (*fakePhotoChannel) Check(context.Context, *config.Config) (string, error) { return "", nil }
func (f *fakePhotoChannel) SendPhoto(_ context.Context, to string, image []byte, caption string) error {
	f.to, f.image, f.caption = to, append([]byte(nil), image...), caption
	return nil
}
