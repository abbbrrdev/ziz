package app

import (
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

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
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
	st, err := store.Open(t.TempDir())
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
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testMailSecretKey())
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
		google: gsvc, mail: mailClient, mailWatch: watch}
	return a, st, gsvc, mailClient, mux
}

func connectHandle(t *testing.T, gsvc *google.Service, handle string) {
	t.Helper()
	raw, err := gsvc.Connect(handle, []string{google.ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if _, err := gsvc.Callback(context.Background(), "code", u.Query().Get("state")); err != nil {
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
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan string{}, wg: &wg}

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
	d := &dispatcher{ctx: ctx, a: a, out: &fakeSender{}, queues: map[string]chan string{}, wg: &wg}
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
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan string{}, wg: &wg}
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
	d := &dispatcher{ctx: ctx, a: a, out: &fakeSender{}, queues: map[string]chan string{}, wg: &wg}
	a.pollMail(context.Background(), d, "tg:1")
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
	state := mustQuery(t, raw, "state")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan string{}, wg: &wg}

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

func mustQuery(t *testing.T, raw, key string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	v := u.Query().Get(key)
	if v == "" {
		t.Fatalf("missing %s in %s", key, raw)
	}
	return v
}
