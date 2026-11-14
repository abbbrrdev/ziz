package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/web"
)

func TestBrowserLiveLinkLandingDoesNotConsumeToken(t *testing.T) {
	links, err := web.NewOneTimeLink(bytes.Repeat([]byte{7}, 32), 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{browserLinks: links}
	token, err := links.Issue("session")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/s/"+token, nil)
	req.SetPathValue("token", token)
	rr := httptest.NewRecorder()
	a.handleBrowserLink(rr, req)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "/s/redeem") {
		t.Fatalf("landing: %d %s", rr.Code, rr.Body.String())
	}
	if _, err = links.Consume(token); err != nil {
		t.Fatalf("landing GET consumed token: %v", err)
	}
	if _, err = links.Consume(token); err == nil {
		t.Fatal("one-time token replay accepted")
	}
}

func TestLiveBrowserActionJobLetsThePersonConfirmOwnClick(t *testing.T) {
	job := liveBrowserActionJob(desktop.Action{Type: "click", X: 100, Y: 200})
	if job.Kind != "step" || !job.AllowIrreversible || len(job.Actions) != 1 || job.Actions[0].Type != "click" {
		t.Fatalf("live action job = %+v", job)
	}
}

func TestSendBrowserResultUsesOnlyPhotoCaptionOnTelegram(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := &telegram.Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if err := sendBrowserResult(t.Context(), router{tg: tg}, "tg:42", "Итог", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths, ","); got != "/bottoken/sendPhoto" {
		t.Fatalf("requests = %s, want only sendPhoto", got)
	}
}

func TestSendBrowserResultUsesPhotoCaptionOnIMessage(t *testing.T) {
	const token = "12345678901234567890123456789012"
	hub := imessage.NewRelayHub(sha256.Sum256([]byte(token)), nil)
	if err := sendBrowserResult(t.Context(), router{im: hub}, "+15550001111", "Итог", []byte("png")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/imessage/poll", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	hub.Handler().ServeHTTP(rec, req)
	var got struct {
		Message *imessage.Delivery `json:"message"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || got.Message == nil || got.Message.Text != "Итог" || string(got.Message.Photo) != "png" {
		t.Fatalf("delivery = %#v, %v", got.Message, err)
	}
}

func TestSendBrowserResultUsesPhotoCaptionOnWhatsApp(t *testing.T) {
	plugin := &fakePhotoChannel{}
	if err := sendBrowserResult(t.Context(), router{plugins: []Channel{plugin}}, "wa:77070000001@s.whatsapp.net", "Итог", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if string(plugin.image) != "png" || plugin.caption != "Итог" {
		t.Fatalf("WhatsApp screenshot = %#v", plugin)
	}
}
