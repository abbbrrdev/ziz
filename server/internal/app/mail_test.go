package app

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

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

	mux := http.NewServeMux()
	gmailSrv := httptest.NewServer(mux)
	t.Cleanup(gmailSrv.Close)
	mailClient := &mail.Client{HTTP: gmailSrv.Client(), BaseURL: gmailSrv.URL}

	watch, err := mail.OpenWatch(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	ag.SetMail(gsvc, mailClient, "off", "")
	a := &app{cfg: &config.Config{Location: loc, MailNotifyLimit: 5}, log: log, store: st, agent: ag,
		google: gsvc, mail: mailClient, mailWatch: watch, web: web.New("https://ziz.example.kz", log),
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
	if _, _, err := gsvc.Callback(context.Background(), "code", state); err != nil {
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

// TestHandleGoogleStartIsAnOGPreviewThatNeverSpendsState: a chat app's link
// preview is a GET on the very link Ziz sends, so that GET must render
// Ziz's own og:title/og:image instead of 302ing straight to Google (where
// the preview would show Google's page, not Ziz's) — and, since the GET is
// all a preview fetcher ever does, repeating it must never spend the
// one-time pending auth. The visible button and <meta refresh> carry the
// real Google URL directly: ResolveStart never deletes it, only Callback
// does, so there is no separate "/go" hop to add here the way the
// cookie-binding connector flow needs one.
func TestHandleGoogleStartIsAnOGPreviewThatNeverSpendsState(t *testing.T) {
	a, _, gsvc, _, _ := newMailTestApp(t, &judgingLLM{})
	raw, err := gsvc.Connect("tg:1", []string{google.ScopeGmailReadonly, google.ScopeGmailCompose})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "https://ziz.example.kz/oauth/google/start/") {
		t.Fatalf("connect_email must hand the person a short start link, not Google's own URL: %s", raw)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/google/start/{state}", a.handleGoogleStart)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(raw)
	wantScope := google.ScopeGmailReadonly + " " + google.ScopeGmailCompose
	var googleURL string
	for i := 0; i < 2; i++ { // repeat the GET a preview fetcher would make
		resp, err := http.Get(srv.URL + u.Path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		text := string(body)
		if resp.StatusCode != http.StatusOK ||
			!strings.Contains(text, `<meta property="og:title" content="Подключить Google к Ziz">`) ||
			!strings.Contains(text, `<meta property="og:image" content="https://ziz.example.kz/og/google.png">`) ||
			!strings.Contains(text, `<meta property="og:image:width" content="1200">`) ||
			!strings.Contains(text, `<meta name="twitter:card" content="summary_large_image">`) {
			t.Fatalf("preview GET %d: status=%d body=%q", i, resp.StatusCode, text)
		}
		i0 := strings.Index(text, `content="0;url=`)
		if i0 < 0 {
			t.Fatalf("no meta refresh in body: %q", text)
		}
		i0 += len(`content="0;url=`)
		googleURL = html.UnescapeString(text[i0 : strings.Index(text[i0:], `"`)+i0])
		if !strings.HasPrefix(googleURL, "https://accounts.google.com/") {
			t.Fatalf("meta refresh should target Google, got %q", googleURL)
		}
	}

	// the actual original bug: scopes must survive intact, not merged into each other
	lu, err := url.Parse(googleURL)
	if err != nil {
		t.Fatal(err)
	}
	if got := lu.Query().Get("scope"); got != wantScope {
		t.Fatalf("scope = %q, want %q", got, wantScope)
	}

	// the GETs above (like a preview fetcher's) must not have spent the
	// pending auth: the real callback still succeeds afterward.
	state := stateFromStart(t, raw)
	if _, _, err := gsvc.Callback(context.Background(), "code", state); err != nil {
		t.Fatalf("callback after repeated preview GETs: %v", err)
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
	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Готово, почта подключена!" {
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
