package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/store"
)

// fakePushSender is app's test double for mobileapi.PushSender — no test in
// this package may hit the real Expo endpoint.
type fakePushSender struct {
	calls [][]mobileapi.ExpoMessage
}

func (f *fakePushSender) Send(_ context.Context, messages []mobileapi.ExpoMessage) ([]mobileapi.ExpoTicket, error) {
	f.calls = append(f.calls, messages)
	out := make([]mobileapi.ExpoTicket, len(messages))
	for i := range out {
		out[i] = mobileapi.ExpoTicket{Status: "ok"}
	}
	return out, nil
}

// newMobilePushTestApp builds *app with ZIZ_PUSH=on and a fake Expo sender
// in place of the real ExpoClient openMobileStores wires by default. wa is
// both the auth-code delivery channel and the real-send destination router
// routes "wa:*" handles to.
func newMobilePushTestApp(t *testing.T) (a *app, wa *fakeChannel, sender *fakePushSender) {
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
	wa = &fakeChannel{}
	a = &app{
		cfg:        &config.Config{Mobile: true, Push: true, PushPerHour: 20, SecretKey: make([]byte, 32), PublicURL: "https://ziz.example.kz", DataDir: t.TempDir()},
		log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		onboarding: ob,
		store:      st,
	}
	if err := a.openMobileStores(a.cfg); err != nil {
		t.Fatal(err)
	}
	sender = &fakePushSender{}
	a.mobile.pushMgr.Sender = sender
	a.mobile.router = router{plugins: []Channel{wa}, push: &pushHook{mgr: a.mobile.pushMgr, lang: a.userLang, log: a.log}}
	ctx, cancel := context.WithCancel(context.Background())
	wg := &sync.WaitGroup{}
	a.startMobileAuthDelivery(ctx, wg)
	t.Cleanup(func() { cancel(); wg.Wait() })
	return a, wa, sender
}

// signInWA drives the real auth/start+verify HTTP flow for "wa:1" and
// returns the bearer token — the same lifecycle TestMobileAuthFullLifecycle
// checks end to end, reused here so push tests start from a signed-in app.
func signInWA(t *testing.T, a *app, mux *http.ServeMux, wa *fakeChannel) string {
	t.Helper()
	rec := doMobile(t, mux, "POST", "/v1/mobile/auth/start", "", map[string]string{"handle": "wa:1"})
	waitMobileAuthDelivery(t, a)
	if rec.Code != http.StatusOK || len(wa.sent) == 0 {
		t.Fatalf("auth/start: status=%d sent=%v", rec.Code, wa.sent)
	}
	code := extractDigits(wa.sent[len(wa.sent)-1])
	rec = doMobile(t, mux, "POST", "/v1/mobile/auth/verify", "", map[string]string{"handle": "wa:1", "code": code})
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/verify: status=%d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("decode token: err=%v body=%s", err, rec.Body)
	}
	return out.Token
}

func TestMobilePushRegisterRequiresAuth(t *testing.T) {
	a, _, _ := newMobilePushTestApp(t)
	mux := mobileMux(a)
	rec := doMobile(t, mux, "POST", "/v1/mobile/push/register", "", map[string]string{"token": "tok", "platform": "ios"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no bearer token: status = %d", rec.Code)
	}
}

func TestMobilePushDisabledReturns404(t *testing.T) {
	a, wa := newMobileAuthTestApp(t) // Push is off in this helper
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)
	rec := doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "tok", "platform": "ios"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("push off: status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestMobilePushRegisterValidation(t *testing.T) {
	a, wa, _ := newMobilePushTestApp(t)
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)

	rec := doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "", "platform": "ios"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty token: status = %d", rec.Code)
	}
	rec = doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "tok", "platform": "windows"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad platform: status = %d", rec.Code)
	}
}

func TestMobilePushRegisterUnregisterLifecycle(t *testing.T) {
	a, wa, _ := newMobilePushTestApp(t)
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)

	rec := doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "ExponentPushToken[x]", "platform": "ios"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("register: status = %d body=%s", rec.Code, rec.Body)
	}
	if targets := a.mobile.push.TokensFor("wa:1"); len(targets) != 1 {
		t.Fatalf("targets = %+v", targets)
	}

	rec = doMobile(t, mux, "DELETE", "/v1/mobile/push/register", token, map[string]string{"token": "ExponentPushToken[x]"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unregister: status = %d body=%s", rec.Code, rec.Body)
	}
	if targets := a.mobile.push.TokensFor("wa:1"); len(targets) != 0 {
		t.Fatalf("targets after unregister = %+v", targets)
	}
}

// TestRouterSendPushesOnRealDelivery is the integration check for the
// feature's core rule: a message Ziz sends on its own initiative, delivered
// for real to a messenger, also reaches the registered device through Expo.
func TestRouterSendPushesOnRealDelivery(t *testing.T) {
	a, wa, sender := newMobilePushTestApp(t)
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)
	doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "ExponentPushToken[x]", "platform": "ios"})

	if err := a.mobile.router.Send(context.Background(), "wa:1", "Напоминание: завтра к зубному в 10:30"); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) == 0 {
		t.Fatal("message never reached the messenger")
	}
	if len(sender.calls) != 1 || len(sender.calls[0]) != 1 {
		t.Fatalf("expo calls = %+v, want exactly one push", sender.calls)
	}
	if sender.calls[0][0].Body != "Напоминание: завтра к зубному в 10:30" {
		t.Fatalf("push body = %q", sender.calls[0][0].Body)
	}
}

// TestRouterSendDoesNotPushACapturedAppReply is rule 3: the mobile app's own
// request must never also trigger a push — the person is already looking
// at the app.
func TestRouterSendDoesNotPushACapturedAppReply(t *testing.T) {
	a, wa, sender := newMobilePushTestApp(t)
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)
	doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "ExponentPushToken[x]", "platform": "ios"})

	sentBefore := len(wa.sent) // signInWA's own login code already landed here
	capture := mobileapi.NewCapture("wa:1", "ru")
	ctx := mobileapi.WithCapture(context.Background(), capture)
	if err := a.mobile.router.Send(ctx, "wa:1", "Ответ прямо в приложение"); err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 0 {
		t.Fatalf("a captured app reply must never push: %+v", sender.calls)
	}
	if len(wa.sent) != sentBefore {
		t.Fatalf("a captured reply must not also go out through the messenger: %v", wa.sent)
	}
}

func TestMydataDeletesPushTokens(t *testing.T) {
	a, wa, _ := newMobilePushTestApp(t)
	mux := mobileMux(a)
	token := signInWA(t, a, mux, wa)
	doMobile(t, mux, "POST", "/v1/mobile/push/register", token, map[string]string{"token": "ExponentPushToken[x]", "platform": "ios"})
	if len(a.mobile.push.TokensFor("wa:1")) != 1 {
		t.Fatal("setup: token not registered")
	}

	m := &myDataManager{a: a, now: time.Now}
	if _, err := m.erase(context.Background(), "wa:1"); err != nil {
		t.Fatal(err)
	}

	if len(a.mobile.push.TokensFor("wa:1")) != 0 {
		t.Fatal("push token survived удали все мои данные")
	}
}
