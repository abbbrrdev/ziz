package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

type fakeChannel struct{ sent []string }

func (f *fakeChannel) Name() string                                          { return config.ChannelWhatsApp }
func (f *fakeChannel) Prefix() string                                        { return "wa:" }
func (f *fakeChannel) Start(context.Context, Host) error                     { return nil }
func (f *fakeChannel) Typing(context.Context, string)                        {}
func (f *fakeChannel) Check(context.Context, *config.Config) (string, error) { return "ok", nil }
func (f *fakeChannel) Send(_ context.Context, to, text string) error {
	f.sent = append(f.sent, to+"|"+text)
	return nil
}

func TestPluginsAndRouting(t *testing.T) {
	wa := &fakeChannel{}
	cfg := &config.Config{Channels: []string{config.ChannelTelegram, config.ChannelWhatsApp}}

	got, err := enabledPlugins(cfg, []Channel{wa})
	if err != nil || len(got) != 1 {
		t.Fatalf("enabled=%v err=%v", got, err)
	}
	if _, err := enabledPlugins(cfg, nil); err == nil || !strings.Contains(err.Error(), "whatsapp") {
		t.Fatalf("missing plugin must explain how to build it, got %v", err)
	}

	r := router{plugins: got}
	if err := r.Send(context.Background(), "wa:77077287356@s.whatsapp.net", "привет"); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 1 || wa.sent[0] != "wa:77077287356@s.whatsapp.net|привет" {
		t.Fatalf("sent %v", wa.sent)
	}
	if err := r.Send(context.Background(), "tg:1", "x"); err == nil {
		t.Fatal("telegram is disabled — must error")
	}
}

func TestLocationSetsCityOnly(t *testing.T) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: st}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // workers exit immediately; we only check what was stored
	var wg sync.WaitGroup
	d := &dispatcher{ctx: ctx, a: a, out: router{}, queues: map[string]chan dispatchMsg{}, wg: &wg}

	a.incomingLocation(d, router{}, "tg:1", 43.2330, 76.9566) // Dostyk Plaza, Almaty
	wg.Wait()
	if u := st.User("tg:1", 0); u.City != 2 {
		t.Fatalf("city = %d, want 2 (Алматы)", u.City)
	}
	a.incomingLocation(d, router{}, "tg:2", 55.7558, 37.6173) // Moscow: no kino.kz city
	wg.Wait()
	if u := st.User("tg:2", 0); u.City != 0 {
		t.Fatalf("Moscow must not set a city, got %d", u.City)
	}
}

// fakeSender is a sender double that records what was sent and never fails.
type fakeSender struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeSender) Send(_ context.Context, to, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to+"|"+text)
	return nil
}
func (f *fakeSender) Typing(context.Context, string)        {}
func (f *fakeSender) OfferLocation(context.Context, string, string, string) {}

func (f *fakeSender) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

// stubLLM always answers with the same fixed text and records what it was asked.
type stubLLM struct {
	mu   sync.Mutex
	text string
	reqs []claude.Request
}

func (s *stubLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, r)
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: s.text}}}, nil
}

func (s *stubLLM) lastPrompt() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	msgs := s.reqs[len(s.reqs)-1].Messages
	return msgs[len(msgs)-1].Content[0].Text
}

func newVoiceTestApp(t *testing.T, sp *speech.Client, llmText string) (*app, *dispatcher, *fakeSender, *stubLLM) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: llmText}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, speech: sp}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}
	return a, d, sender, llm
}

func waitForSent(t *testing.T, sender *fakeSender, n int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := sender.snapshot(); len(got) >= n {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d sent message(s), got %v", n, sender.snapshot())
	return nil
}

func TestIncomingVoiceNotAllowed(t *testing.T) {
	a, d, _, _ := newVoiceTestApp(t, nil, "ignored")
	a.cfg.AllowedHandles = map[string]bool{"+77010000000": true} // "tg:1" is not on it

	a.incomingVoice(d, router{}, "tg:1", []byte("audio"), "audio/ogg")
	if _, ok := d.queues["tg:1"]; ok {
		t.Fatal("a disallowed sender must never reach the dispatcher")
	}
}

func TestIncomingVoiceWithoutSpeechKey(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "ок, напиши текстом")
	a.incomingVoice(d, router{}, "tg:1", []byte("audio"), "audio/ogg")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|ок, напиши текстом" {
		t.Fatalf("sent = %v", got)
	}
	if prompt := llm.lastPrompt(); !strings.Contains(prompt, "нет доступа к распознаванию речи") {
		t.Fatalf("prompt should explain voice is unsupported:\n%s", prompt)
	}
}

func TestIncomingVoiceTranscribesAndReplies(t *testing.T) {
	sttSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"text":"привет из голосового"}`))
	}))
	t.Cleanup(sttSrv.Close)
	sp := &speech.Client{APIKey: "x", Model: "gpt-4o-mini-transcribe", BaseURL: sttSrv.URL, HTTP: sttSrv.Client()}

	a, d, sender, llm := newVoiceTestApp(t, sp, "Услышал: привет!")
	a.incomingVoice(d, router{}, "tg:1", []byte("fake-ogg-bytes"), "audio/ogg")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Услышал: привет!" {
		t.Fatalf("sent = %v", got)
	}
	prompt := llm.lastPrompt()
	if !strings.Contains(prompt, "привет из голосового") || !strings.Contains(prompt, "Голосовое") {
		t.Fatalf("prompt should carry the transcription, tagged as voice:\n%s", prompt)
	}
}

func TestIncomingVoiceTranscriptionFailure(t *testing.T) {
	sttSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(sttSrv.Close)
	sp := &speech.Client{APIKey: "x", Model: "m", BaseURL: sttSrv.URL, HTTP: sttSrv.Client()}

	a, d, sender, llm := newVoiceTestApp(t, sp, "попробуй ещё раз")
	a.incomingVoice(d, router{}, "tg:1", []byte("audio"), "audio/ogg")

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|попробуй ещё раз" {
		t.Fatalf("sent = %v", got)
	}
	if prompt := llm.lastPrompt(); !strings.Contains(prompt, "технический сбой") {
		t.Fatalf("prompt should explain the technical failure:\n%s", prompt)
	}
}
