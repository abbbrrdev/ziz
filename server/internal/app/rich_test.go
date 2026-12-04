package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/render"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/weather"
	"github.com/rauan/ziz/internal/widget"
)

// scriptedLLM answers each Create call with the next response from resps, in
// order — used where a fixed stubLLM text isn't enough (a tool_use round
// trip is needed, e.g. the confirm-tap test below).
type scriptedLLM struct {
	resps []*claude.Response
	reqs  []claude.Request
}

func (l *scriptedLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	l.reqs = append(l.reqs, r)
	resp := l.resps[0]
	l.resps = l.resps[1:]
	return resp, nil
}

// fakePollChannel is a WhatsApp-like plugin: an ordinary Channel that also
// supports starting a personal native poll (pollSender).
type fakePollChannel struct {
	fakeChannel
	polls []string // "to|question|opt1,opt2"
}

func (f *fakePollChannel) SendPoll(_ context.Context, to, question string, options []string) (string, error) {
	f.polls = append(f.polls, to+"|"+question+"|"+strings.Join(options, ","))
	return "native-1", nil
}

func testOptions() rich.Options {
	return rich.Options{Title: "Кино на вечер", Items: []rich.Option{
		{Title: "Дюна", Subtitle: "19:30", Choice: "Дюна в 19:30"},
		{Title: "Аватар", Subtitle: "21:00", Choice: "Аватар в 21:00", URL: "https://kino.kz/tickets"},
	}}
}

// TestShowOptionsRejectsDuplicateUnansweredCard is the regression test for a
// model re-asking show_options on every reply: the identical card (same
// title+options) for the same person, not yet answered, must not go out a
// second time — ShowOptions returns rich.ErrAlreadyShown and nothing new is
// sent. Once answered, the same card may be shown again.
func TestShowOptionsRejectsDuplicateUnansweredCard(t *testing.T) {
	var sends int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			sends++
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{tg: tg}, nil)

	if err := rm.ShowOptions(context.Background(), "tg:42", nil, testOptions()); err != nil {
		t.Fatal(err)
	}
	if sends != 1 {
		t.Fatalf("first card: sends = %d, want 1", sends)
	}

	if err := rm.ShowOptions(context.Background(), "tg:42", nil, testOptions()); !errors.Is(err, rich.ErrAlreadyShown) {
		t.Fatalf("duplicate err = %v, want ErrAlreadyShown", err)
	}
	if sends != 1 {
		t.Fatalf("duplicate must not send again: sends = %d", sends)
	}

	// A different card (different title) for the same person is not a duplicate.
	other := testOptions()
	other.Title = "Другой вечер"
	if err := rm.ShowOptions(context.Background(), "tg:42", nil, other); err != nil {
		t.Fatal(err)
	}
	if sends != 2 {
		t.Fatalf("a different card must send: sends = %d", sends)
	}
}

// TestShowOptionsTelegramSendsWidgetWhenEnabled checks that with
// ZIZ_TG_WIDGETS=on and a working sendWidget, a private chat gets a live
// Widget (not the button card) and the batch is bound to that message.
func TestShowOptionsTelegramSendsWidgetWhenEnabled(t *testing.T) {
	var sawWidget, sawCard bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendWidget"):
			sawWidget = true
			w.Write([]byte(`{"ok":true,"result":{"message_id":90}}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sawCard = true
			w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			w.Write([]byte(`{"ok":true,"result":{}}`))
		}
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: true}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{tg: tg}, nil)

	if err := rm.ShowOptions(context.Background(), "tg:42", nil, testOptions()); err != nil {
		t.Fatal(err)
	}
	if !sawWidget || sawCard {
		t.Fatalf("sawWidget=%v sawCard=%v, want widget only", sawWidget, sawCard)
	}
}

// TestShowOptionsTelegramFallsBackToCardOnSendWidgetError checks that a
// sendWidget failure (any reason) falls back to the task-13 button card
// instead of losing the message.
func TestShowOptionsTelegramFallsBackToCardOnSendWidgetError(t *testing.T) {
	var sawCard bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendWidget"):
			w.Write([]byte(`{"ok":false,"error_code":400,"description":"widget rejected"}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sawCard = true
			w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			w.Write([]byte(`{"ok":true,"result":{}}`))
		}
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: true}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{tg: tg}, nil)

	if err := rm.ShowOptions(context.Background(), "tg:42", nil, testOptions()); err != nil {
		t.Fatal(err)
	}
	if !sawCard {
		t.Fatal("sendWidget error must fall back to the button card, but no sendMessage happened")
	}
}

// TestShowOptionsTelegramConfirmShapeUsesConfirmWidget checks that a 2-item
// Да/Нет show_options card (persona.go's confirmation convention) renders
// as the dedicated confirm Widget, not the generic options one.
func TestShowOptionsTelegramConfirmShapeUsesConfirmWidget(t *testing.T) {
	var sentHTML string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendWidget") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentHTML, _ = body["html"].(string)
			w.Write([]byte(`{"ok":true,"result":{"message_id":91}}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: true}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{tg: tg}, nil)

	confirm := rich.Options{Title: "Забронировать столик на 4, пт 20:00?", Items: []rich.Option{
		{Title: "✅ Да", Choice: "да"}, {Title: "✖️ Нет", Choice: "нет"},
	}}
	if err := rm.ShowOptions(context.Background(), "tg:42", nil, confirm); err != nil {
		t.Fatal(err)
	}
	confirmHTML, err := widget.HTML(widget.Confirm)
	if err != nil {
		t.Fatal(err)
	}
	if sentHTML != confirmHTML {
		t.Fatal("confirm-shaped show_options must use the confirm widget template")
	}
}

// TestShowOptionsWhatsAppSendsCleanTextAndPoll checks the WhatsApp personal
// rendering: no "**" markdown artifacts, a ticket link kept as text, and a
// native poll with matching labels bound to the same action batch.
// TestShowOptionsTelegramButtonRowIncludesMapURL is the regression test for
// bug 6: a place with no street address gets a "📍 На карте" button next to
// the "Выбрать N" one, instead of the model having to print coordinates.
func TestOptionsWithLinksAppendsMapURLLine(t *testing.T) {
	opts := rich.Options{Title: "Кафе", Items: []rich.Option{
		{Title: "Кафе без улицы", MapURL: "https://2gis.kz/geo/71.44,51.18"},
	}}
	text := optionsWithLinks(opts, "ru")
	if !strings.Contains(text, "1) [📍 На карте](https://2gis.kz/geo/71.44,51.18)") {
		t.Fatalf("text = %q, missing the map link line", text)
	}
}

func TestShowOptionsTelegramButtonRowIncludesMapURL(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			_ = jsonDecode(r, &body)
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{tg: tg}, nil)

	opts := rich.Options{Title: "Кафе", Items: []rich.Option{
		{Title: "Кафе без улицы", MapURL: "https://2gis.kz/geo/71.44,51.18"},
		{Title: "Кафе с адресом", Subtitle: "Кунаева 10"},
	}}
	if err := rm.ShowOptions(context.Background(), "tg:42", nil, opts); err != nil {
		t.Fatal(err)
	}
	markup, ok := body["reply_markup"].(map[string]any)
	if !ok {
		t.Fatalf("no reply_markup: %#v", body)
	}
	rows := markup["inline_keyboard"].([]any)
	row0 := rows[0].([]any)
	if len(row0) != 2 || row0[1].(map[string]any)["text"] != "📍 На карте" || row0[1].(map[string]any)["url"] != "https://2gis.kz/geo/71.44,51.18" {
		t.Fatalf("row 0 (addressless place) = %v, want a 📍 На карте button", row0)
	}
	row1 := rows[1].([]any)
	if len(row1) != 1 {
		t.Fatalf("row 1 (addressed place) = %v, want no map button", row1)
	}
}

func TestShowOptionsWhatsAppSendsCleanTextAndPoll(t *testing.T) {
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	wa := &fakePollChannel{}
	r := router{plugins: []Channel{wa}}
	a := &app{log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, r, nil)

	if err := rm.ShowOptions(context.Background(), "wa:1", nil, testOptions()); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 1 {
		t.Fatalf("sent = %v", wa.sent)
	}
	// The fake plugin stores raw Markdown (the real channel renders it on
	// Send); what matters here is that render.WhatsApp leaves it clean.
	text := strings.SplitN(wa.sent[0], "|", 2)[1]
	if rendered := render.WhatsApp(text); strings.Contains(rendered, "**") {
		t.Fatalf("whatsapp text keeps markdown asterisks after rendering: %q", rendered)
	}
	if !strings.Contains(text, "https://kino.kz/tickets") {
		t.Fatalf("whatsapp text drops the ticket link: %q", text)
	}
	if len(wa.polls) != 1 || wa.polls[0] != "wa:1|Кино на вечер|Дюна,Аватар" {
		t.Fatalf("polls = %v", wa.polls)
	}
}

// fakeIMessage is a minimal iMessageSender double — iMessage has no
// buttons, poll or widget, so ShowOptions' default branch is the only path
// that ever calls it in these tests.
type fakeIMessage struct{ sent []string }

func (f *fakeIMessage) Send(_ context.Context, _, text string) error {
	f.sent = append(f.sent, text)
	return nil
}
func (f *fakeIMessage) SendGroup(context.Context, string, string) error            { return nil }
func (f *fakeIMessage) SendPhoto(context.Context, string, []byte, string) error    { return nil }
func (f *fakeIMessage) SendDocument(context.Context, string, string, []byte) error { return nil }
func (f *fakeIMessage) SendAudio(context.Context, string, string, []byte) error    { return nil }

// TestShowOptionsDefaultChannelSendsPlainListWithHint is the regression test
// for the iMessage bug: no buttons exist there, so show_options must fall
// back to a single short numbered list (no title heading, no duplicated
// bold captions) carrying its own "reply with a number or name" hint — and
// must not send any second message about a "card".
func TestShowOptionsDefaultChannelSendsPlainListWithHint(t *testing.T) {
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	im := &fakeIMessage{}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{im: im}, nil)

	opts := rich.Options{Title: "Что подключить?", Items: []rich.Option{
		{Title: "Google Календарь"},
		{Title: "Gmail"},
	}}
	if err := rm.ShowOptions(context.Background(), "+77011234567", nil, opts); err != nil {
		t.Fatal(err)
	}
	if len(im.sent) != 1 {
		t.Fatalf("sent = %v, want exactly one message", im.sent)
	}
	want := "1. Google Календарь\n2. Gmail\nНапиши номер или название"
	if im.sent[0] != want {
		t.Fatalf("sent = %q, want %q", im.sent[0], want)
	}
	if strings.Contains(im.sent[0], "карточ") || strings.Contains(im.sent[0], "кнопк") {
		t.Fatalf("text-only fallback must never mention a card or buttons: %q", im.sent[0])
	}
}

func TestAskChoiceTelegramTapRemovesButtonsAndFeedsAgent(t *testing.T) {
	var keyboard, cleared map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = jsonDecode(r, &body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage") && body["reply_markup"] != nil:
			keyboard = body
		case strings.HasSuffix(r.URL.Path, "/editMessageReplyMarkup"):
			cleared = body
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	st := st2(t)
	loc, _ := time.LoadLocation("Asia/Almaty")
	llm := &stubLLM{text: "ок"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{Buttons: true, AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, actions: actions}
	r := router{tg: tg}
	rm := newRichManager(a, r, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan dispatchMsg{}, wg: &wg}

	choices := rich.Choices{Title: "Когда?", Buttons: []rich.Choice{
		{Label: "Сегодня", Value: "сегодня"}, {Label: "Завтра", Value: "завтра"},
		{Label: "В пятницу", Value: "в пятницу"}, {Label: "Другая дата", Value: "выбрать дату"},
	}}
	if err := rm.AskChoice(ctx, "tg:42", nil, choices); err != nil {
		t.Fatal(err)
	}
	markup, ok := keyboard["reply_markup"].(map[string]any)
	if !ok {
		t.Fatalf("button keyboard = %#v", keyboard)
	}
	rows := markup["inline_keyboard"].([]any)
	if len(rows) != 2 || len(rows[0].([]any)) != 3 || len(rows[1].([]any)) != 1 {
		t.Fatalf("button rows = %#v, want 3 + 1", rows)
	}
	data := rows[0].([]any)[1].(map[string]any)["callback_data"].(string)
	if !strings.HasPrefix(data, "btn:") {
		t.Fatalf("callback data = %q", data)
	}
	a.handleTelegramOption(ctx, d, r, telegram.Message{ChatID: 42, MessageID: 77, CallbackID: "cb", CallbackData: data}, strings.TrimPrefix(data, "btn:"))
	deadline := time.Now().Add(3 * time.Second)
	for len(llm.reqs) == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if prompt := llm.lastPrompt(); prompt != "завтра" {
		t.Fatalf("agent prompt = %q", prompt)
	}
	if cleared == nil || cleared["chat_id"] != 42.0 || cleared["message_id"] != 77.0 {
		t.Fatalf("clear markup = %#v", cleared)
	}
	if _, err := actions.Resolve(strings.TrimPrefix(data, "btn:"), "tg:42", "", ""); !errors.Is(err, action.ErrExpired) {
		t.Fatalf("selected button remains active: %v", err)
	}
}

func TestAskChoiceFallsBackToNumberedTextOutsideTelegram(t *testing.T) {
	choices := rich.Choices{Title: "Когда?", Buttons: []rich.Choice{{Label: "Сегодня", Value: "сегодня"}, {Label: "Завтра", Value: "завтра"}}}
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	wa := &fakePollChannel{}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), actions: actions}
	rm := newRichManager(a, router{plugins: []Channel{wa}}, nil)
	if err := rm.AskChoice(context.Background(), "wa:1", nil, choices); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "Ответь цифрой.") || len(wa.polls) != 0 {
		t.Fatalf("whatsapp fallback = sent:%v polls:%v", wa.sent, wa.polls)
	}

	im := &fakeIMessage{}
	rm = newRichManager(a, router{im: im}, nil)
	if err := rm.AskChoice(context.Background(), "+77011234567", nil, choices); err != nil {
		t.Fatal(err)
	}
	if len(im.sent) != 1 || !strings.Contains(im.sent[0], "1. Сегодня") || !strings.Contains(im.sent[0], "Напиши номер") {
		t.Fatalf("imessage fallback = %v", im.sent)
	}
}

// TestIncomingResolvesNumberedOptionReply checks that a clean "2" reply to a
// show_options card feeds the agent the chosen option's exact phrase, not
// the digit — this is what lets a "да"/"нет" choice satisfy explicitYes.
func TestIncomingResolvesNumberedOptionReply(t *testing.T) {
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := actions.CreateBatch("wa:1", "", "", "", "options", "Кино", []string{"Дюна", "Аватар"}, []string{"Дюна в 19:30", "Аватар в 21:00"}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "ок"}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, actions: actions}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}

	a.incoming(d, router{}, "wa:1", "2")
	waitForSent(t, sender, 1)
	if prompt := llm.lastPrompt(); prompt != "Аватар в 21:00" {
		t.Fatalf("prompt = %q, want the resolved choice", prompt)
	}
}

// TestHandleTelegramOptionAuthorOnly checks the group-card rule: only the
// person who triggered show_options may press its buttons, and a wrong
// author gets a blocking alert instead of a toast.
func TestHandleTelegramOptionAuthorOnly(t *testing.T) {
	var alerts, toasts []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/answerCallbackQuery") {
			var body map[string]any
			_ = jsonDecode(r, &body)
			if show, _ := body["show_alert"].(bool); show {
				alerts = append(alerts, body)
			} else {
				toasts = append(toasts, body)
			}
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, acts, err := actions.CreateBatch("tgg:1", "tgg:1", "tg:7", "", "options", "Кино", []string{"Дюна", "Аватар"}, []string{"Дюна в 19:30", "Аватар в 21:00"})
	if err != nil {
		t.Fatal(err)
	}

	gs, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "Понял, беру Дюну"}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st2(t), loc, 1, log, nil)
	a := &app{cfg: &config.Config{Groups: "live", GroupMaxDay: 100, Location: loc}, log: log, agent: ag, groups: gs, actions: actions}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &dispatcher{ctx: ctx, a: a, queues: map[string]chan dispatchMsg{}, wg: &sync.WaitGroup{}}
	gm := newGroupManager(a, d)
	a.groupManager = gm
	ag.SetGroupActions(gm)
	ch := &fakeGroupChannel{}
	gm.AddChannel("telegram", ch)

	r := router{tg: tg}
	m := telegram.Message{ChatID: 1, ChatType: "group", UserID: 8, CallbackID: "cb-wrong", FirstName: "Бек"}
	a.handleTelegramOption(ctx, d, r, m, acts[0].ID)
	time.Sleep(50 * time.Millisecond)
	if len(alerts) != 1 {
		t.Fatalf("wrong author must get a show_alert, got alerts=%v toasts=%v", alerts, toasts)
	}
	if replies, _ := ch.snapshot(); len(replies) != 0 {
		t.Fatalf("wrong author must not reach the group conversation: %v", replies)
	}

	m.UserID, m.CallbackID = 7, "cb-right"
	a.handleTelegramOption(ctx, d, r, m, acts[0].ID)
	got, _ := waitForGroupReplies(t, ch, 1)
	if got[0] != "|Понял, беру Дюну" {
		t.Fatalf("replies = %v", got)
	}
	if prompt := llm.lastPrompt(); !strings.HasSuffix(prompt, "Дюна в 19:30") {
		t.Fatalf("prompt = %q, want the resolved choice", prompt)
	}
	if len(toasts) != 1 {
		t.Fatalf("correct author should get a plain toast, got %v", toasts)
	}
}

// TestHandleTelegramWidgetQuery checks the task-14 glue: ResolveWidget rejects
// a widget_query that isn't bound to that exact message (always still
// answering within the fake 15s window), and a correctly bound one feeds the
// agent the resolved choice, exactly like a button press would.
func TestHandleTelegramWidgetQuery(t *testing.T) {
	var answers, edits []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/answerWidgetQuery"):
			var body map[string]any
			_ = jsonDecode(r, &body)
			answers = append(answers, body)
		case strings.HasSuffix(r.URL.Path, "/editMessageWidgetData"):
			var body map[string]any
			_ = jsonDecode(r, &body)
			edits = append(edits, body)
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	batch, acts, err := actions.CreateBatch("tg:42", "", "", "", "confirm", "Забронировать?", []string{"Да", "Нет"}, []string{"да", "нет"})
	if err != nil {
		t.Fatal(err)
	}
	confirmData, err := (widget.ConfirmData{Question: "Забронировать?", YesID: acts[0].ID, NoID: acts[1].ID}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := actions.BindWidget(batch.ID, 42, 55, confirmData); err != nil {
		t.Fatal(err)
	}

	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "ок, бронирую"}
	st := st2(t)
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, actions: actions}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	r := router{tg: tg}
	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan dispatchMsg{}, wg: &wg}

	// Wrong message id — the widget_query must be rejected without reaching the agent.
	wrong := telegram.Message{ChatID: 42, WidgetQueryID: "wq-wrong", WidgetData: acts[0].ID, WidgetMessageID: 999}
	a.handleTelegramWidgetQuery(ctx, d, r, wrong)
	if len(llm.reqs) != 0 {
		t.Fatal("wrong message id must not reach the model")
	}
	if len(answers) != 1 || answers[0]["data"] != "forbidden" {
		t.Fatalf("answers = %v", answers)
	}

	right := telegram.Message{ChatID: 42, WidgetQueryID: "wq-right", WidgetData: acts[0].ID, WidgetMessageID: 55}
	a.handleTelegramWidgetQuery(ctx, d, r, right)
	deadline := time.Now().Add(3 * time.Second)
	for len(llm.reqs) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(answers) != 2 || answers[1]["data"] != "ok" {
		t.Fatalf("answers = %v", answers)
	}
	const wantPrompt = "[Нажал «Да» в карточке «Забронировать?»] да"
	if prompt := llm.lastPrompt(); prompt != wantPrompt {
		t.Fatalf("prompt = %q, want %q", prompt, wantPrompt)
	}
	if len(edits) != 1 || edits[0]["chat_data"] == nil || !strings.Contains(edits[0]["chat_data"].(string), `"d":"yes"`) {
		t.Fatalf("edits = %v, want chat_data with d:yes", edits)
	}
	if got, _ := actions.Batch(batch.ID); !strings.Contains(got.WidgetData, `"d":"yes"`) {
		t.Fatalf("stored WidgetData not updated: %q", got.WidgetData)
	}
}

// newConfirmTestApp wires a minimal app for the pending-action integration
// tests below: a fake Telegram HTTP server (cards go out through it, but
// its response body is never inspected), real action.Store/pending.Store
// in temp dirs, and a confirmManager wired into the agent exactly as
// serve() does.
func newConfirmTestApp(t *testing.T, llm agent.LLM, wa *fakeSender) (*app, *dispatcher, router) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	t.Cleanup(srv.Close)
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	pendingStore, err := pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := st2(t)
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	ag.SetOutreach(svc)
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, actions: actions, pending: pendingStore, outreach: svc}
	r := router{tg: tg}
	rm := newRichManager(a, r, nil)
	a.confirm = newConfirmManager(a, rm)
	ag.SetConfirmGate(a.confirm)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var wg sync.WaitGroup
	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan dispatchMsg{}, wg: &wg}
	return a, d, r
}

// TestConfirmationTextReplyExecutesPendingActionExactlyOnce is the
// regression test for docs/security-audit-2026-11.md #9, in the exact
// shape the finding itself asks for: a gated tool call (contact_business)
// must not send anything by itself — proposing it only creates a pending
// action and shows its own card. A literal "да" reply then executes it
// directly (internal/app's resolveAction), without the model ever being
// asked to decide whether to send again — and a second "да" is a no-op.
func TestConfirmationTextReplyExecutesPendingActionExactlyOnce(t *testing.T) {
	wa := &fakeSender{}
	llm := &scriptedLLM{resps: []*claude.Response{
		// Only ever asked to narrate an already-done fact — never to decide
		// whether to send.
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Написал в Хинкальную, жду ответ 👌"}}},
	}}
	a, d, r := newConfirmTestApp(t, llm, wa)

	args := json.RawMessage(`{"business":"Хинкальная, Кунаева 10","phone":"+7 701 111 22 33","purpose":"столик на 4, сегодня 19:00",
		"message":"Здравствуйте! Можно столик на 4 человека сегодня на 19:00?"}`)
	if err := a.confirm.Propose(context.Background(), "tg:42", nil, "contact_business", "Написать «Хинкальная»: столик на 4", "", args); err != nil {
		t.Fatal(err)
	}
	if len(wa.snapshot()) != 0 {
		t.Fatalf("proposing must not send anything: wa.sent = %v", wa.snapshot())
	}

	a.incoming(d, r, "tg:42", "да")
	if got := wa.snapshot(); len(got) != 1 || !strings.HasPrefix(got[0], "wa:+77713061616|") {
		t.Fatalf("a verified да must send exactly once: wa.sent = %v", got)
	}

	// A second "да" (replay, or a stray later message) must not resend.
	a.incoming(d, r, "tg:42", "да")
	if got := wa.snapshot(); len(got) != 1 {
		t.Fatalf("replaying да must not send again: wa.sent = %v", got)
	}
}

// TestConfirmationRejectCancelsWithoutSending covers the "Нет" half of the
// same card: nothing is ever sent, and the pending action is consumed
// (not left around for a later stray "да" to still approve).
func TestConfirmationRejectCancelsWithoutSending(t *testing.T) {
	wa := &fakeSender{}
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Хорошо, не пишу"}}},
	}}
	a, d, r := newConfirmTestApp(t, llm, wa)

	args := json.RawMessage(`{"business":"Хинкальная","phone":"+77011112233","purpose":"столик","message":"Здравствуйте"}`)
	if err := a.confirm.Propose(context.Background(), "tg:42", nil, "contact_business", "Написать «Хинкальная»", "", args); err != nil {
		t.Fatal(err)
	}

	a.incoming(d, r, "tg:42", "нет")
	if got := wa.snapshot(); len(got) != 0 {
		t.Fatalf("rejecting must not send: wa.sent = %v", got)
	}

	// A late "да" against the same (now-resolved) card must not send either.
	a.incoming(d, r, "tg:42", "да")
	if got := wa.snapshot(); len(got) != 0 {
		t.Fatalf("да after нет must not send: wa.sent = %v", got)
	}
}

// TestConfirmationArgumentChangeBurnsOldCard covers rule #3: proposing the
// same owner+kind again with different arguments must burn the first card
// — a late "да" against it must not send with the OLD arguments, and must
// not touch the new one either (a specific card answers only itself).
func TestConfirmationArgumentChangeBurnsOldCard(t *testing.T) {
	wa := &fakeSender{}
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ok"}}},
	}}
	a, d, r := newConfirmTestApp(t, llm, wa)

	argsA := json.RawMessage(`{"business":"A","phone":"+77011112233","purpose":"x","message":"to A"}`)
	if err := a.confirm.Propose(context.Background(), "tg:42", nil, "contact_business", "Написать A", "", argsA); err != nil {
		t.Fatal(err)
	}
	argsB := json.RawMessage(`{"business":"B","phone":"+77022223344","purpose":"x","message":"to B"}`)
	if err := a.confirm.Propose(context.Background(), "tg:42", nil, "contact_business", "Написать B", "", argsB); err != nil {
		t.Fatal(err)
	}

	a.incoming(d, r, "tg:42", "да")
	got := wa.snapshot()
	if len(got) != 1 || !strings.Contains(got[0], "+77022223344") {
		t.Fatalf("да must resolve to the newest card (B), got wa.sent = %v", got)
	}
}

func st2(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func jsonDecode(r *http.Request, v *map[string]any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// fakeWebTaskBrowser is agent.BrowserTasks, minimal enough to prove the
// web_task resume path (internal/app/browserbase.go) threads a confirmed
// tap through to a real StartAt call, without the full browserbase.Manager
// step sequence.
type fakeWebTaskBrowser struct {
	owner, taskID string
	confirmed     bool
	confirmOK     bool
}

func (f *fakeWebTaskBrowser) Start(ctx context.Context, owner, taskID, instruction string, confirmed bool) (string, error) {
	return f.StartAt(ctx, owner, taskID, instruction, "", confirmed)
}
func (f *fakeWebTaskBrowser) StartAt(_ context.Context, owner, taskID, _, _ string, confirmed bool) (string, error) {
	f.owner, f.taskID, f.confirmed = owner, taskID, confirmed
	return "session-1", nil
}
func (f *fakeWebTaskBrowser) Stop(string) bool         { return false }
func (f *fakeWebTaskBrowser) Confirm(_, _ string) bool { return f.confirmOK }

// TestWebTaskConfirmationResumesExactlyOnce is the app-level half of
// docs/security-audit-2026-11.md #9's "browser booking" migration: the
// browserbase automation's own AskConfirmation callback now proposes
// through the common pending-action mechanism instead of calling AskChoice
// directly, and a verified "да" resumes the paused session — never the
// model deciding to call web_task(confirmed:true) on its own.
func TestWebTaskConfirmationResumesExactlyOnce(t *testing.T) {
	wa := &fakeSender{}
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Отправил форму"}}},
	}}
	a, d, r := newConfirmTestApp(t, llm, wa)
	browser := &fakeWebTaskBrowser{confirmOK: true}
	a.agent.SetBrowser(browser)

	args, _ := json.Marshal(map[string]any{"instruction": "продолжить", "confirmed": true})
	if err := a.confirm.Propose(context.Background(), "tg:42", nil, "web_task", "Отправить форму регистрации", "", args); err != nil {
		t.Fatal(err)
	}
	if browser.owner != "" {
		t.Fatalf("proposing must not resume the session: browser=%+v", browser)
	}

	a.incoming(d, r, "tg:42", "да")
	if browser.owner != "tg:42" || !browser.confirmed {
		t.Fatalf("a verified да must resume exactly once: browser=%+v", browser)
	}
}

// Bug: a cake list in a WhatsApp group was rendered with the ticket
// template — three "🎟 Билеты" lines with the same shop URL.
func TestOptionsWithLinksProductsSharedURLOneMenuLine(t *testing.T) {
	u := "https://taptatti.kz/ru"
	opts := rich.Options{Title: "Торты", Items: []rich.Option{
		{Title: "Трилече", Price: "12 000 ₸", URL: u},
		{Title: "Медовик", Price: "10 000 ₸", URL: u},
		{Title: "Наполеон", Price: "11 000 ₸", URL: u},
	}}
	text := optionsWithLinks(opts, "ru")
	if strings.Contains(text, "Билеты") {
		t.Fatalf("product list labelled as tickets: %q", text)
	}
	if strings.Count(text, u) != 1 || !strings.Contains(text, "[📋 Меню]("+u+")") {
		t.Fatalf("want one menu line, got %q", text)
	}
}

func TestOptionsWithLinksProductItemLinksAndTickets(t *testing.T) {
	opts := rich.Options{Kind: rich.KindProduct, Title: "Торты", Items: []rich.Option{
		{Title: "Трилече", URL: "https://taptatti.kz/p/1"},
		{Title: "Медовик", URL: "https://taptatti.kz/p/2"},
	}}
	text := optionsWithLinks(opts, "ru")
	if !strings.Contains(text, "1) [🛍 Подробнее](https://taptatti.kz/p/1)") {
		t.Fatalf("product link label wrong: %q", text)
	}
	tickets := rich.Options{Title: "Сеансы", Items: []rich.Option{
		{Title: "19:30", URL: "https://kino.kz/s/1"}, {Title: "21:40", URL: "https://kino.kz/s/2"},
	}}
	if text := optionsWithLinks(tickets, "ru"); !strings.Contains(text, "1) [🎟 Билеты](https://kino.kz/s/1)") {
		t.Fatalf("ticket label lost: %q", text)
	}
}
