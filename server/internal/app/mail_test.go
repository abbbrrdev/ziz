package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
	"github.com/rauan/ziz/internal/web"
)

func testMailSecretKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// judgingLLM answers agent.JudgeEmail's prompt with a fixed verdict and any
// other prompt (the normal chat loop) with a fixed chat reply, so one fake
// can drive both the importance check and the dispatcher's agent.Handle call.
type judgingLLM struct {
	important bool
	reason    string
	chatReply string
}

func (j *judgingLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	text := r.Messages[len(r.Messages)-1].Content[0].Text
	if strings.Contains(text, "важное письмо") {
		b, _ := json.Marshal(map[string]any{"important": j.important, "reason": j.reason})
		return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: string(b)}}}, nil
	}
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: j.chatReply}}}, nil
}

func newMailTestApp(t *testing.T, llm agent.LLM) (*app, *store.Store, *google.Service, *mail.Client, *http.ServeMux) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)

	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeGmailReadonly + " " + google.ScopeGmailCompose + " " + google.ScopeGmailSend,
		})
	}))
	t.Cleanup(oauth.Close)
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testMailSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	gmailSrv := httptest.NewServer(mux)
	t.Cleanup(gmailSrv.Close)
	mailClient := &mail.Client{HTTP: gmailSrv.Client(), BaseURL: gmailSrv.URL}

	watch, err := mail.OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}

	ag.SetMail(gsvc, mailClient, "off", "")
	a := &app{cfg: &config.Config{Location: loc, MailNotifyLimit: 5}, log: log, store: st, agent: ag,
		google: gsvc, mail: mailClient, mailWatch: watch, actions: actions, oauthIdentityClient: &http.Client{Transport: identityTestTransport{}}, web: web.New("https://ziz.example.kz", log),
		clock: func() time.Time { return time.Date(2026, time.January, 1, 12, 0, 0, 0, loc) }}
	return a, st, gsvc, mailClient, mux
}

func connectHandle(t *testing.T, gsvc *google.Service, handle string) {
	t.Helper()
	raw, err := gsvc.Connect(handle, []string{google.ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, raw)
	if _, _, err := testGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
}

func TestPollMailDispatchesImportantMessage(t *testing.T) {
	llm := &judgingLLM{important: true, reason: "дедлайн по оплате", chatReply: "Передал!"}
	a, st, gsvc, _, mux := newMailTestApp(t, llm)
	connectHandle(t, gsvc, "tg:1")
	_ = st.SetMailNotify("tg:1", true)
	_ = a.mailWatch.Seed("tg:1", "100")

	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("startHistoryId") != "100" {
			t.Fatalf("startHistoryId=%q", r.URL.Query().Get("startHistoryId"))
		}
		json.NewEncoder(w).Encode(map[string]any{
			"history":   []map[string]any{{"messagesAdded": []map[string]any{{"message": map[string]string{"id": "m1"}}}}},
			"historyId": "200",
		})
	})
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1", "labelIds": []string{"INBOX"},
			"payload": map[string]any{"headers": []map[string]string{
				{"name": "From", "value": "askar@x.kz"}, {"name": "Subject", "value": "Счёт за аренду"},
			}},
		})
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}

	a.pollMail(context.Background(), d, "tg:1")

	if a.mailWatch.HistoryID("tg:1") != "200" {
		t.Fatalf("history id should advance, got %q", a.mailWatch.HistoryID("tg:1"))
	}
	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Передал!" {
		t.Fatalf("sent = %v", got)
	}
}

func TestPollMailSkipsWhenNotifyOff(t *testing.T) {
	llm := &judgingLLM{important: true, reason: "x", chatReply: "x"}
	a, st, gsvc, _, mux := newMailTestApp(t, llm)
	connectHandle(t, gsvc, "tg:1")
	_ = st.SetMailNotify("tg:1", false) // explicitly off
	_ = a.mailWatch.Seed("tg:1", "100")
	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("must not poll Gmail when notifications are off")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	d := &dispatcher{ctx: ctx, a: a, out: &fakeSender{}, queues: map[string]chan dispatchMsg{}, wg: &wg}
	a.pollMail(context.Background(), d, "tg:1")
}

func TestGoogleOAuthCallbackLogHidesProviderError(t *testing.T) {
	const marker = "oauth-provider-secret-marker"
	a, _, gsvc, _, _ := newMailTestApp(t, &judgingLLM{})
	link, err := gsvc.Connect("tg:private-handle", []string{google.ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, link)
	_, binding, ok := gsvc.BeginAuthorization(state)
	if !ok {
		t.Fatal("could not begin OAuth authorization")
	}
	badProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"` + marker + `"}`))
	}))
	defer badProvider.Close()
	gsvc.TokenEndpoint = badProvider.URL
	var logs bytes.Buffer
	a.log = slog.New(slog.NewTextHandler(&logs, nil))
	req := httptest.NewRequest(http.MethodGet, "/oauth/google/callback?code=private-code&state="+state, nil)
	req.AddCookie(&http.Cookie{Name: oauthBindingCookieName("google", state), Value: binding})
	rec := httptest.NewRecorder()
	a.handleGoogleCallback(rec, req, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if got := logs.String(); strings.Contains(got, marker) || strings.Contains(got, state) || strings.Contains(got, "tg:private-handle") {
		t.Fatalf("OAuth log leaked callback/provider data: %s", got)
	}
}

func TestPollMailFailureLogHidesIdentifiersAndProviderBody(t *testing.T) {
	const marker = "provider-body-secret-marker"
	a, _, gsvc, _, mux := newMailTestApp(t, &judgingLLM{})
	connectHandle(t, gsvc, "tg:private-handle")
	if err := a.mailWatch.Seed("tg:private-handle", "100"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetMailNotify("tg:private-handle", true); err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(marker))
	})
	var logs bytes.Buffer
	a.log = slog.New(slog.NewTextHandler(&logs, nil))
	a.pollMail(context.Background(), &dispatcher{a: a}, "tg:private-handle")
	if got := logs.String(); strings.Contains(got, marker) || strings.Contains(got, "tg:private-handle") || strings.Contains(got, "historyId") {
		t.Fatalf("mail log leaked sensitive detail: %s", got)
	}
}

func TestPollMailSkipsBulkMail(t *testing.T) {
	llm := &judgingLLM{important: true, reason: "x", chatReply: "x"}
	a, st, gsvc, _, mux := newMailTestApp(t, llm)
	connectHandle(t, gsvc, "tg:1")
	_ = st.SetMailNotify("tg:1", true)
	_ = a.mailWatch.Seed("tg:1", "100")

	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"history":   []map[string]any{{"messagesAdded": []map[string]any{{"message": map[string]string{"id": "m1"}}}}},
			"historyId": "200",
		})
	})
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1", "labelIds": []string{"CATEGORY_PROMOTIONS"},
			"payload": map[string]any{"headers": []map[string]string{{"name": "Subject", "value": "Скидка 50%"}}},
		})
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}
	a.pollMail(context.Background(), d, "tg:1")

	time.Sleep(100 * time.Millisecond)
	if len(sender.snapshot()) != 0 {
		t.Fatalf("promo mail must never trigger a notice, got %v", sender.snapshot())
	}
}

func TestPollMailRespectsQuietHours(t *testing.T) {
	llm := &judgingLLM{important: true, reason: "x", chatReply: "x"}
	a, st, gsvc, _, mux := newMailTestApp(t, llm)
	connectHandle(t, gsvc, "tg:1")
	_ = st.SetMailNotify("tg:1", true)
	_ = a.mailWatch.Seed("tg:1", "100")
	a.clock = func() time.Time { return time.Date(2026, 11, 9, 23, 0, 0, 0, a.cfg.Location) }
	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("must not poll Gmail during quiet hours")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	d := &dispatcher{ctx: ctx, a: a, out: &fakeSender{}, queues: map[string]chan dispatchMsg{}, wg: &wg}
	a.pollMail(context.Background(), d, "tg:1")
}

// Preview GETs leave the state usable; only the POST starts the flow once.
func TestHandleGoogleStartIsAnOGPreviewThatNeverSpendsState(t *testing.T) {
	a, _, gsvc, _, _ := newMailTestApp(t, &judgingLLM{})
	raw, err := gsvc.Connect("tg:1", []string{google.ScopeGmailReadonly, google.ScopeGmailCompose})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, raw)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/google/start/{state}", a.handleGoogleStart)
	mux.HandleFunc("POST /oauth/google/go/{state}", a.handleGoogleGo)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for i := 0; i < 2; i++ {
		resp, err := client.Get(srv.URL + "/oauth/google/start/" + state)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `<meta property="og:title"`) || !strings.Contains(string(body), `<form method="post"`) || strings.Contains(string(body), `http-equiv="refresh"`) {
			t.Fatalf("preview %d: %d %s", i, resp.StatusCode, body)
		}
	}
	resp, err := client.Post(srv.URL+"/oauth/google/go/"+state, "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound || len(resp.Cookies()) != 1 {
		t.Fatalf("go: %d %v", resp.StatusCode, resp.Cookies())
	}
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := location.Query().Get("scope"), "openid email "+google.ScopeGmailReadonly+" "+google.ScopeGmailCompose; got != want {
		t.Fatalf("scope %q want %q", got, want)
	}
	if _, _, err := gsvc.Callback(context.Background(), "code", state, resp.Cookies()[0].Value); err != nil {
		t.Fatalf("bound callback: %v", err)
	}
	again, err := client.Post(srv.URL+"/oauth/google/go/"+state, "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Body.Close()
	if again.StatusCode != http.StatusNotFound {
		t.Fatalf("repeated go: %d", again.StatusCode)
	}
}

func TestHandleGoogleStartUnknownStateShowsFriendlyPage(t *testing.T) {
	a, _, _, _, _ := newMailTestApp(t, &judgingLLM{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/google/start/{state}", a.handleGoogleStart)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/oauth/google/start/not-a-real-state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "устарела") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
}

func TestHandleGoogleCallback(t *testing.T) {
	llm := &judgingLLM{important: false, reason: "", chatReply: "Готово, почта подключена!"}
	a, st, gsvc, _, mux := newMailTestApp(t, llm)
	mux.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"emailAddress": "rauan@gmail.com", "historyId": "42"})
	})

	raw, err := gsvc.Connect("tg:1", []string{google.ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, raw)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}

	req := httptest.NewRequest(http.MethodGet, "/oauth/google/callback?code=abc&state="+state, nil)
	_, binding, _ := gsvc.BeginAuthorization(state)
	req.AddCookie(&http.Cookie{Name: oauthBindingCookieName("google", state), Value: binding})
	w := httptest.NewRecorder()
	a.handleGoogleCallback(w, req, d)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Готово") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if a.mailWatch.HistoryID("tg:1") != "42" {
		t.Fatalf("history id should be seeded from profile, got %q", a.mailWatch.HistoryID("tg:1"))
	}
	if !st.User("tg:1", 0).MailNotify {
		t.Fatal("mail notifications should turn on automatically")
	}
	got := waitForSent(t, sender, 2)
	if !strings.Contains(got[0], "Подключён Gmail: owner@example.test") || got[1] != "tg:1|Готово, почта подключена!" {
		t.Fatalf("sent = %v", got)
	}
	if email := gsvc.Email("tg:1"); email != "rauan@gmail.com" {
		t.Fatalf("email = %q", email)
	}
}

// stateFromStart extracts the state from a short /oauth/google/start/<state>
// link — Connect returns that now, not Google's own URL (see internal/google).
func stateFromStart(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if state == "" {
		t.Fatalf("no state in %s", raw)
	}
	return state
}
