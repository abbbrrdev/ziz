package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// scriptedMobileLLM is agent_test.go's scriptedLLM, copied here instead of
// exported from the agent package (which rightly keeps it test-only).
type scriptedMobileLLM struct {
	resps []*claude.Response
}

func (s *scriptedMobileLLM) Create(context.Context, claude.Request) (*claude.Response, error) {
	resp := s.resps[0]
	s.resps = s.resps[1:]
	return resp, nil
}

func textResponse(text string) *claude.Response {
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: text}}}
}

// newMobileChatTestApp builds a full app around llm: store, onboarding (one
// admitted "wa:1" person), the agent with rich actions wired so show_options
// reaches richManager exactly as it would in production, and mobileapi's
// stores. r.plugins carries wa so a card/text that escapes capture (a bug)
// would show up as a message to the real channel, not silently vanish.
func newMobileChatTestApp(t *testing.T, llm agent.LLM) (*app, *fakeChannel) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	ob, err := onboarding.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ob.Legacy("wa:1", "v1", time.Now()); err != nil {
		t.Fatal(err)
	}
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, time.UTC, 1, log, nil)

	wa := &fakeChannel{}
	cfg := &config.Config{Mobile: true, SecretKey: make([]byte, 32), PublicURL: "https://ziz.example.kz", DataDir: t.TempDir()}
	a := &app{cfg: cfg, log: log, store: st, onboarding: ob, actions: actions, agent: ag}
	if err := a.openMobileStores(cfg); err != nil {
		t.Fatal(err)
	}
	r := router{publicURL: cfg.PublicURL, plugins: []Channel{wa}}
	a.mobile.router = r
	a.mobile.router.mobileFiles = a.mobile.files
	a.agent.SetRichActions(newRichManager(a, r, nil))
	return a, wa
}

func mobileToken(t *testing.T, a *app, handle string) string {
	t.Helper()
	token, err := a.mobile.auth.IssueToken(handle)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestMobileSendTextRoundTrips(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{textResponse("Привет! Чем помочь?")}}
	a, wa := newMobileChatTestApp(t, llm)
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	rec := doMobile(t, mux, "POST", "/v1/mobile/chats/ziz/messages", token, map[string]string{"text": "Привет"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct {
		Sent    mobileapi.Message
		Replies []mobileapi.Message
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Sent.Type != "text" || out.Sent.Text != "Привет" || !out.Sent.Author.IsMe {
		t.Fatalf("sent = %+v", out.Sent)
	}
	if len(out.Replies) != 1 || out.Replies[0].Type != "text" || out.Replies[0].Text != "Привет! Чем помочь?" || !out.Replies[0].Author.IsAI {
		t.Fatalf("replies = %+v", out.Replies)
	}
	// Never leaked to the real channel — docs/tasks/48-mobile-api.md: "Ответы в мессенджер НЕ дублировать".
	if len(wa.sent) != 0 {
		t.Fatalf("leaked to messenger: %v", wa.sent)
	}
	// And it's in the journal for next time GET .../messages is called.
	entries, err := a.mobile.journal.List("wa:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Channel != "app" || entries[1].Channel != "app" {
		t.Fatalf("journal = %+v", entries)
	}
}

func TestMobileSendPhotoUploadsAndEchoesURI(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{textResponse("Красиво!")}}
	a, _ := newMobileChatTestApp(t, llm)
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	var body strings.Builder
	const boundary = "X-TEST-BOUNDARY"
	body.WriteString("--" + boundary + "\r\n")
	body.WriteString("Content-Disposition: form-data; name=\"text\"\r\n\r\nсмотри\r\n")
	body.WriteString("--" + boundary + "\r\n")
	body.WriteString("Content-Disposition: form-data; name=\"image\"; filename=\"photo.jpg\"\r\nContent-Type: image/jpeg\r\n\r\n")
	body.WriteString("\xff\xd8\xff\xe0fake-jpeg-bytes")
	body.WriteString("\r\n--" + boundary + "--\r\n")

	req := httptest.NewRequest(http.MethodPost, "/v1/mobile/chats/ziz/messages", strings.NewReader(body.String()))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Sent mobileapi.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Sent.Type != "image" || !strings.HasPrefix(out.Sent.URI, "https://ziz.example.kz/v1/mobile/files/") {
		t.Fatalf("sent = %+v", out.Sent)
	}

	// The uploaded photo is fetchable back from its signed URL.
	token2 := strings.TrimPrefix(out.Sent.URI, "https://ziz.example.kz/v1/mobile/files/")
	fileReq := httptest.NewRequest(http.MethodGet, "/v1/mobile/files/"+token2, nil)
	fileRec := httptest.NewRecorder()
	mux.ServeHTTP(fileRec, fileReq)
	if fileRec.Code != http.StatusOK || fileRec.Body.Len() == 0 {
		t.Fatalf("file fetch status=%d len=%d", fileRec.Code, fileRec.Body.Len())
	}
}

func TestMobileChoicesCardTranslation(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: "show_options",
			Input: json.RawMessage(`{"title":"Какой сеанс?","items":[{"title":"18:00"},{"title":"20:30"}]}`)}}},
		textResponse("Вот варианты 👆"),
	}}
	a, wa := newMobileChatTestApp(t, llm)
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	rec := doMobile(t, mux, "POST", "/v1/mobile/chats/ziz/messages", token, map[string]string{"text": "Хочу в кино"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Replies []mobileapi.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Replies) != 2 {
		t.Fatalf("replies = %+v", out.Replies)
	}
	if out.Replies[0].Type != "choices" || len(out.Replies[0].Options) != 2 || out.Replies[0].Options[0].Label != "18:00" {
		t.Fatalf("replies[0] = %+v", out.Replies[0])
	}
	if out.Replies[1].Type != "text" || out.Replies[1].Text != "Вот варианты 👆" {
		t.Fatalf("replies[1] = %+v", out.Replies[1])
	}
	if len(wa.sent) != 0 {
		t.Fatalf("card leaked to messenger: %v", wa.sent)
	}
}

// TestMobileConfirmCardResolvesByOpaqueID is the mobile half of
// docs/security-audit-2026-11.md #9: a gated tool call (contact_business)
// must not send anything from the mobile chat either — the confirm card's
// "choices" carry the real action id as Value (never literal да/нет, see
// showOptions), and posting that id back as the next message resolves and
// executes exactly once, without the model deciding to send again.
func TestMobileConfirmCardResolvesByOpaqueID(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: "contact_business", Input: json.RawMessage(
			`{"business":"Хинкальная","phone":"+77011112233","purpose":"столик","message":"Здравствуйте"}`)}}},
		textResponse("Показал подтверждение"),
		textResponse("Написал в Хинкальную"),
	}}
	a, _ := newMobileChatTestApp(t, llm)
	wa := &fakeSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc
	a.agent.SetOutreach(svc)
	pendingStore, err := pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.pending = pendingStore
	a.confirm = newConfirmManager(a, newRichManager(a, a.mobile.router, nil))
	a.agent.SetConfirmGate(a.confirm)
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	rec := doMobile(t, mux, "POST", "/v1/mobile/chats/ziz/messages", token, map[string]string{"text": "забронируй столик в Хинкальной"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Replies []mobileapi.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var actionID string
	for _, m := range out.Replies {
		if m.Type == "choices" {
			for _, opt := range m.Options {
				if opt.Label == "Да" {
					actionID = opt.Value
				}
			}
		}
	}
	if actionID == "" {
		t.Fatalf("no Да choice among replies: %+v", out.Replies)
	}
	if len(wa.snapshot()) != 0 {
		t.Fatalf("nothing must be sent before a verified Да: wa.sent = %v", wa.snapshot())
	}

	rec = doMobile(t, mux, "POST", "/v1/mobile/chats/ziz/messages", token, map[string]string{"text": actionID})
	if rec.Code != http.StatusOK {
		t.Fatalf("status after tap = %d body=%s", rec.Code, rec.Body)
	}
	if got := wa.snapshot(); len(got) != 1 || !strings.HasPrefix(got[0], "wa:+77713061616|") {
		t.Fatalf("tapping Да must send exactly once: wa.sent = %v", got)
	}
}

func TestMobileLinkCardTranslation(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{textResponse("Готово! Вот ссылка:\nhttps://ziz.example.kz/i/abcd1234")}}
	a, _ := newMobileChatTestApp(t, llm)
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	rec := doMobile(t, mux, "POST", "/v1/mobile/chats/ziz/messages", token, map[string]string{"text": "Сделай приглашение"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	var out struct{ Replies []mobileapi.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var sawLink bool
	for _, m := range out.Replies {
		if m.Type == "link" && strings.Contains(m.URL, "/i/abcd1234") && m.Cover != nil {
			sawLink = true
		}
	}
	if !sawLink {
		t.Fatalf("no link message among replies: %+v", out.Replies)
	}
}

// TestMobileSeatmapSurvivesJournalRoundTrip is the regression test for a bug
// where a seatmap message rendered fine on the turn it was sent but came
// back with no seats (Rows undefined on the mobile side) after the chat
// screen reloaded from history — richFromMessage/journalMessages are the
// round trip a reply actually takes through the journal, and RichPayload
// had no Rows field to carry it through.
func TestMobileSeatmapSurvivesJournalRoundTrip(t *testing.T) {
	sent := mobileapi.Message{Type: "seatmap", Title: "Arsenal, зал 3", Rows: []mobileapi.SeatmapRow{
		{Label: "5", Seats: []mobileapi.SeatmapSeat{{Place: "8", X: 8, Status: "free"}, {Place: "9", X: 9, Status: "taken"}}},
	}}
	rich := richFromMessage(sent)
	if rich == nil || len(rich.Rows) == 0 {
		t.Fatalf("richFromMessage dropped Rows: %+v", rich)
	}
	entry := mobileapi.JournalEntry{Role: "assistant", Channel: "app", Text: "", At: time.Now(), Rich: rich}
	got := journalMessages([]mobileapi.JournalEntry{entry}, "ru")
	if len(got) != 1 || got[0].Type != "seatmap" || len(got[0].Rows) != 1 || len(got[0].Rows[0].Seats) != 2 {
		t.Fatalf("seatmap did not survive the journal round trip: %+v", got)
	}
}

func TestMobileSkillsPersonalToggleAnd409(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	rec := doMobile(t, mux, "GET", "/v1/mobile/skills", token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var list struct{ Skills []mobileapi.Skill }
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var onID, offID string
	for _, s := range list.Skills {
		if s.Enabled && onID == "" {
			onID = s.ID
		}
		if !s.Enabled && offID == "" {
			offID = s.ID
		}
	}
	if onID == "" || offID == "" {
		t.Fatalf("need one enabled and one disabled skill: %+v", list.Skills)
	}

	// Personal opt-out of a globally-enabled skill: allowed.
	rec = doMobile(t, mux, "PATCH", "/v1/mobile/skills/"+onID, token, map[string]bool{"enabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle off status = %d body=%s", rec.Code, rec.Body)
	}
	var skill mobileapi.Skill
	if err := json.Unmarshal(rec.Body.Bytes(), &skill); err != nil || skill.Enabled {
		t.Fatalf("skill = %+v err=%v", skill, err)
	}

	// Turning on a globally-disabled skill: 409.
	rec = doMobile(t, mux, "PATCH", "/v1/mobile/skills/"+offID, token, map[string]bool{"enabled": true})
	if rec.Code != http.StatusConflict {
		t.Fatalf("enable globally-off status = %d body=%s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), mobileapi.ErrSkillUnavailable.Error()) {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestMobileJournalShowsMessengerHistory(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	// Simulate what dispatcher.worker does for an ordinary Telegram/WhatsApp
	// turn — the journal write happens there, not inside agent.Handle.
	now := time.Now()
	if err := a.mobile.journal.Append("wa:1",
		mobileapi.JournalEntry{Role: "user", Channel: "messenger", Text: "какая погода", At: now},
		mobileapi.JournalEntry{Role: "assistant", Channel: "messenger", Text: "Сегодня +5", At: now.Add(time.Second)},
	); err != nil {
		t.Fatal(err)
	}

	rec := doMobile(t, mux, "GET", "/v1/mobile/chats/ziz/messages", token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var out struct{ Messages []mobileapi.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Messages) != 2 || out.Messages[0].Text != "какая погода" || out.Messages[1].Text != "Сегодня +5" {
		t.Fatalf("messages = %+v", out.Messages)
	}
	if !out.Messages[0].Author.IsMe || !out.Messages[1].Author.IsAI {
		t.Fatalf("authors = %+v / %+v", out.Messages[0].Author, out.Messages[1].Author)
	}
}

func TestMobileClearMessagesErasesJournalAndAgentHistory(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")

	if err := a.mobile.journal.Append("wa:1",
		mobileapi.JournalEntry{Role: "user", Channel: "app", Text: "привет", At: time.Now()},
	); err != nil {
		t.Fatal(err)
	}
	a.store.AppendHistory("wa:1", store.Turn{Role: "user", Text: "отдельная история", At: time.Now()})

	rec := doMobile(t, mux, "DELETE", "/v1/mobile/chats/ziz/messages", token, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}

	entries, err := a.mobile.journal.List("wa:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("journal not cleared: %+v", entries)
	}

	// Clearing the chat is a genuinely fresh start: the mobile app and
	// Telegram/WhatsApp share the same handle and the same agent history, so
	// clearing it here means Ziz starts over on every channel, not just the
	// app's own view.
	if u := a.store.User("wa:1", 0); len(u.History) != 0 {
		t.Fatalf("agent history should be cleared too: %+v", u.History)
	}

	// 404 for any chat id other than "ziz" (mirrors every other mobile chat
	// handler — there is only one chat today).
	rec = doMobile(t, mux, "DELETE", "/v1/mobile/chats/group-dr/messages", token, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}

	// The chat-list preview must show the default placeholder, not fall back
	// to the (unrelated, un-cleared) legacy history — that fallback is only
	// for a handle that has never had a journal at all.
	rec = doMobile(t, mux, "GET", "/v1/mobile/chats/ziz", token, nil)
	var chat mobileapi.Chat
	if err := json.Unmarshal(rec.Body.Bytes(), &chat); err != nil {
		t.Fatal(err)
	}
	if chat.LastMessage != "Напишите Ziz" {
		t.Fatalf("cleared chat's preview = %q, want the default placeholder", chat.LastMessage)
	}
}

func TestMobileDeleteAllDataRemovesTokensAndJournal(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	token := mobileToken(t, a, "wa:1")
	if err := a.mobile.journal.Append("wa:1", mobileapi.JournalEntry{Role: "user", Text: "привет", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.mobile.skills.SetEnabled("wa:1", "egov", false, a.mobileSkillDefs("wa:1")); err == nil {
		// ok if it happens to be globally enabled in this build's defaults; either way DeleteOwner below must clear it
	}

	m := &myDataManager{a: a, now: time.Now}
	if _, err := m.erase(context.Background(), "wa:1"); err != nil {
		t.Fatal(err)
	}

	if _, ok := a.mobile.auth.Resolve(token); ok {
		t.Fatal("token still resolves after data deletion")
	}
	entries, err := a.mobile.journal.List("wa:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("journal survived deletion: %+v", entries)
	}
}
