package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/store"
)

// newMobileAuthTestApp builds just enough of *app for the auth endpoints:
// onboarding (one admitted "wa:1" person) and mobileapi's auth store, wired
// through a fakeChannel so a code "send" is observable without Telegram.
func newMobileAuthTestApp(t *testing.T) (*app, *fakeChannel) {
	t.Helper()
	ob, err := onboarding.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ob.Legacy("wa:1", "v1", time.Now()); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	wa := &fakeChannel{}
	a := &app{
		cfg:        &config.Config{Mobile: true, SecretKey: make([]byte, 32), PublicURL: "https://ziz.example.kz", DataDir: t.TempDir()},
		log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		onboarding: ob,
		store:      st,
	}
	if err := a.openMobileStores(a.cfg); err != nil {
		t.Fatal(err)
	}
	a.mobile.router = router{plugins: []Channel{wa}}
	ctx, cancel := context.WithCancel(context.Background())
	wg := &sync.WaitGroup{}
	a.startMobileAuthDelivery(ctx, wg)
	t.Cleanup(func() { cancel(); wg.Wait() })
	return a, wa
}

func mobileMux(a *app) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/mobile/auth/start", a.handleMobileAuthStart)
	mux.HandleFunc("POST /v1/mobile/auth/verify", a.handleMobileAuthVerify)
	mux.HandleFunc("POST /v1/mobile/auth/logout", a.handleMobileAuthLogout)
	mux.HandleFunc("POST /v1/mobile/auth/rotate", a.handleMobileAuthRotate)
	mux.HandleFunc("GET /v1/mobile/chats", a.mobileAuthed(a.handleMobileChats))
	mux.HandleFunc("GET /v1/mobile/chats/{id}", a.mobileAuthed(a.handleMobileChat))
	mux.HandleFunc("GET /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileMessages))
	mux.HandleFunc("POST /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileSendMessage))
	mux.HandleFunc("DELETE /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileClearMessages))
	mux.HandleFunc("POST /v1/mobile/chats/{id}/read", a.mobileAuthed(a.handleMobileRead))
	mux.HandleFunc("GET /v1/mobile/skills", a.mobileAuthed(a.handleMobileSkillsList))
	mux.HandleFunc("PATCH /v1/mobile/skills/{id}", a.mobileAuthed(a.handleMobileSkillPatch))
	mux.HandleFunc("GET /v1/mobile/files/{token}", a.handleMobileFile)
	mux.HandleFunc("POST /v1/mobile/push/register", a.mobileAuthed(a.handleMobilePushRegister))
	mux.HandleFunc("DELETE /v1/mobile/push/register", a.mobileAuthed(a.handleMobilePushUnregister))
	return mux
}

func doMobile(t *testing.T, mux *http.ServeMux, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestMobileAuthStartUnknownHandleLooksLikeSuccessWithEmptyChannel(t *testing.T) {
	a, wa := newMobileAuthTestApp(t)
	mux := mobileMux(a)
	rec := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:999999999"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct {
		OK      bool   `json:"ok"`
		Channel string `json:"channel"`
	}
	// {ok:true, channel:""} — same shape as a found handle, but never a
	// guessed channel: an unknown handle must not be made to look like WhatsApp.
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.OK || out.Channel != "" {
		t.Fatalf("body = %s", rec.Body)
	}
	if len(wa.sent) != 0 {
		t.Fatalf("a code was sent to an unknown handle: %v", wa.sent)
	}
}

func TestMobileAuthStartKnownAndUnknownHaveSameResponse(t *testing.T) {
	a, _ := newMobileAuthTestApp(t)
	mux := mobileMux(a)
	known := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	unknown := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:999999999"})
	if known.Code != unknown.Code || known.Body.String() != unknown.Body.String() {
		t.Fatalf("known response=%d %s; unknown response=%d %s", known.Code, known.Body, unknown.Code, unknown.Body)
	}
}

func TestMobileAuthFullLifecycle(t *testing.T) {
	a, wa := newMobileAuthTestApp(t)
	mux := mobileMux(a)

	rec := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("start status = %d body=%s", rec.Code, rec.Body)
	}
	waitMobileAuthDelivery(t, a)
	if len(wa.sent) != 1 || !strings.HasPrefix(wa.sent[0], "wa:1|") || !strings.Contains(wa.sent[0], "Код для входа в приложение Ziz") {
		t.Fatalf("sent = %v", wa.sent)
	}
	code := extractDigits(wa.sent[0])

	// Wrong code.
	rec = doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": wrongCodeFor(code)})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code status = %d", rec.Code)
	}

	// Right code.
	rec = doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": code})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Token, Name string }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("body = %s", rec.Body)
	}

	// The token now works.
	rec = doMobile(t, mux, "GET", "/v1/mobile/chats", out.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("chats status = %d body=%s", rec.Code, rec.Body)
	}

	// No token at all.
	rec = doMobile(t, mux, "GET", "/v1/mobile/chats", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token status = %d", rec.Code)
	}
	// Someone else's token.
	rec = doMobile(t, mux, "GET", "/v1/mobile/chats", "not-a-real-token", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bogus token status = %d", rec.Code)
	}

	// Revoke, then the same token is rejected.
	rec = doMobile(t, mux, "POST", "/v1/mobile/auth/logout", out.Token, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", rec.Code)
	}
	rec = doMobile(t, mux, "GET", "/v1/mobile/chats", out.Token, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d", rec.Code)
	}
}

func TestMobileAuthCodeExpired(t *testing.T) {
	a, _ := newMobileAuthTestApp(t)
	mux := mobileMux(a)
	now := time.Now()
	a.mobile.auth.SetClock(func() time.Time { return now })

	doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	now = now.Add(11 * time.Minute)

	rec := doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": "000000"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestMobileAuthBlocksAfterTooManyWrongCodes(t *testing.T) {
	a, wa := newMobileAuthTestApp(t)
	mux := mobileMux(a)
	startRec := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	waitMobileAuthDelivery(t, a)
	if startRec.Code != http.StatusOK || len(wa.sent) == 0 {
		t.Fatalf("start status = %d body=%s sent=%v", startRec.Code, startRec.Body, wa.sent)
	}
	code := extractDigits(wa.sent[0])
	wrong := wrongCodeFor(code)

	var rec *httptest.ResponseRecorder
	for i := 0; i < 5; i++ {
		rec = doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": wrong})
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after 5 wrong attempts: status = %d body=%s", rec.Code, rec.Body)
	}
	wrongBody := rec.Body.String()
	// Blocked and wrong-code responses are deliberately indistinguishable.
	rec = doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": code})
	if rec.Code != http.StatusUnauthorized || rec.Body.String() != wrongBody {
		t.Fatalf("blocked response differs: status=%d body=%s want=%s", rec.Code, rec.Body, wrongBody)
	}
}

func TestMobileAuthStartDoesNotLogIdentifiers(t *testing.T) {
	a, _ := newMobileAuthTestApp(t)
	var buf bytes.Buffer
	a.log = slog.New(slog.NewTextHandler(&buf, nil))
	mux := mobileMux(a)
	doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:999999999999"})
	if logged := buf.String(); strings.Contains(logged, "wa:1") || strings.Contains(logged, "999999999999") {
		t.Fatalf("log leaked an identifier: %s", logged)
	}
}

// extractDigits pulls the 6-digit code out of a fakeChannel "to|text" entry
// — only the text half, since "to" (e.g. "wa:1") has digits of its own.
func extractDigits(sent string) string {
	_, text, _ := strings.Cut(sent, "|")
	var digits []rune
	for _, r := range text {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	return string(digits)
}

func wrongCodeFor(code string) string {
	b := []byte(code)
	if b[0] == '9' {
		b[0] = '0'
	} else {
		b[0]++
	}
	return string(b)
}

func waitMobileAuthDelivery(t *testing.T, a *app) {
	t.Helper()
	if a.mobile.authDelivery == nil {
		t.Fatal("auth delivery worker not started")
	}
	barrier := make(chan struct{})
	select {
	case a.mobile.authDelivery.jobs <- mobileAuthJob{barrier: barrier}:
	case <-time.After(time.Second):
		t.Fatal("auth delivery queue is full")
	}
	select {
	case <-barrier:
	case <-time.After(time.Second):
		t.Fatal("auth delivery worker did not drain queue")
	}
}
