package app

import (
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

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/weather"
)

type telegramBusinessCall struct {
	method string
	body   map[string]any
}

var telegramBusinessTestKey = []byte("01234567890123456789012345678901")

func newTelegramBusinessTest(t *testing.T, mode, testTo string, canReply bool) (*businessManager, *[]telegramBusinessCall, func()) {
	t.Helper()
	var mu sync.Mutex
	calls := []telegramBusinessCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls = append(calls, telegramBusinessCall{method: r.URL.Path, body: body})
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	loc, _ := time.LoadLocation("Asia/Almaty")
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	llm := &stubLLM{text: "Да, конечно."}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &app{cfg: &config.Config{DataDir: t.TempDir(), Location: loc, Outreach: mode, TGBusinessTestTo: testTo, SecretKey: telegramBusinessTestKey}, log: log, store: st,
		agent: agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)}
	tg := telegram.New("TOKEN", log)
	tg.BaseURL, tg.HTTP = srv.URL, srv.Client()
	bs, err := business.Open(a.cfg.DataDir, 7, a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	m := &businessManager{a: a, tg: tg, store: bs, timer: map[int64]*time.Timer{}}
	m.connection(&telegram.BusinessConnection{ID: "connection-1", UserID: 42, UserChatID: 42, CanReply: canReply, Enabled: true, CreatedAt: time.Now()})
	cleanup := func() { srv.Close() }
	return m, &calls, cleanup
}

func stopBusinessTimer(m *businessManager, owner int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if timer := m.timer[owner]; timer != nil {
		timer.Stop()
	}
}

func TestTelegramBusinessIncomingDraftConfirmedSend(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	ctx := context.Background()
	m.incoming(ctx, telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, FirstName: "Аня", Text: "Ты сегодня будешь?", Date: time.Now()})
	stopBusinessTimer(m, 42)
	m.flush(ctx, 42)
	drafts := m.store.PendingDrafts(42, false)
	if len(drafts) != 1 || drafts[0].Text != "Да, конечно." {
		t.Fatalf("drafts = %#v", drafts)
	}
	m.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackID: "cb1", CallbackData: "biz:send:" + drafts[0].ID})
	var sent map[string]any
	for _, call := range *calls {
		if strings.HasSuffix(call.method, "/sendMessage") && call.body["business_connection_id"] == "connection-1" {
			sent = call.body
		}
	}
	if sent == nil || sent["chat_id"] != float64(77) {
		t.Fatalf("confirmed business send = %#v", *calls)
	}
	if got, _ := m.store.Draft(drafts[0].ID); got.Status != business.StatusSent {
		t.Fatalf("draft status = %#v", got)
	}
	if history := m.a.store.User("tg:42", 0).History; len(history) != 0 {
		t.Fatalf("business chat leaked into normal history: %#v", history)
	}
}

func TestTelegramBusinessNeverReachesLongTermMemory(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	long, err := memory.Open(m.a.cfg.DataDir, telegramBusinessTestKey, 365, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.a.agent.SetMemory(long)
	m.incoming(context.Background(), telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, FirstName: "Аня", Text: "секрет Business клиента", Date: time.Now()})
	stopBusinessTimer(m, 42)
	if got, err := long.Search(context.Background(), "tg:42", "секрет Business", time.Time{}, 5); err != nil || len(got) != 0 {
		t.Fatalf("business content entered long-term memory: %#v, %v", got, err)
	}
}

func TestTelegramBusinessNoReplyPermissionCopiesInstead(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", false)
	defer cleanup()
	ctx := context.Background()
	m.incoming(ctx, telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, FirstName: "Аня", Text: "Привет", Date: time.Now()})
	stopBusinessTimer(m, 42)
	m.flush(ctx, 42)
	draft := m.store.PendingDrafts(42, false)[0]
	m.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackID: "cb1", CallbackData: "biz:copy:" + draft.ID})
	for _, call := range *calls {
		if call.body["business_connection_id"] != nil {
			t.Fatalf("sent through business connection without rights: %#v", call)
		}
	}
	if got, _ := m.store.Draft(draft.ID); got.Status != business.StatusSent {
		t.Fatalf("copied draft status = %#v", got)
	}
}

func TestTelegramBusinessDisabledConnectionStopsNewDrafts(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	m.connection(&telegram.BusinessConnection{ID: "connection-1", UserID: 42, UserChatID: 42, Enabled: false, CreatedAt: time.Now()})
	m.incoming(context.Background(), telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, Text: "Привет", Date: time.Now()})
	if drafts := m.store.PendingDrafts(42, false); len(drafts) != 0 {
		t.Fatalf("disabled connection created drafts: %#v", drafts)
	}
}

func TestStartTelegramBusinessWithoutSecretKeyLeavesFeatureOff(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &app{cfg: &config.Config{TGBusiness: true, DataDir: t.TempDir()}, log: log}
	if err := a.startBusiness(context.Background(), router{tg: telegram.New("TOKEN", log)}, &sync.WaitGroup{}); err != nil {
		t.Fatal(err)
	}
	if a.business != nil {
		t.Fatal("Telegram Business started without ZIZ_SECRET_KEY")
	}
}

func TestTelegramBusinessSkipAndTestModeTarget(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "test", "tg:999", true)
	defer cleanup()
	ctx := context.Background()
	m.incoming(ctx, telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, Text: "Привет", Date: time.Now()})
	stopBusinessTimer(m, 42)
	draft := m.store.PendingDrafts(42, false)[0]
	m.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackID: "cb1", CallbackData: "biz:skip:" + draft.ID})
	if got, _ := m.store.Draft(draft.ID); got.Status != business.StatusSkipped {
		t.Fatalf("skipped draft status = %#v", got)
	}
	m.incoming(ctx, telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 10, UserID: 77, Text: "А это отправь", Date: time.Now()})
	stopBusinessTimer(m, 42)
	draft = m.store.PendingDrafts(42, false)[0]
	m.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackID: "cb2", CallbackData: "biz:send:" + draft.ID})
	for _, call := range *calls {
		if call.body["business_connection_id"] == "connection-1" && call.body["chat_id"] != float64(999) {
			t.Fatalf("test-mode business send reached peer: %#v", call)
		}
	}
}

func TestTelegramBusinessTestModeWithoutTargetShowsOwnerOnly(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "test", "", true)
	defer cleanup()
	ctx := context.Background()
	m.incoming(ctx, telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, Text: "Привет", Date: time.Now()})
	stopBusinessTimer(m, 42)
	draft := m.store.PendingDrafts(42, false)[0]
	m.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackID: "cb1", CallbackData: "biz:send:" + draft.ID})
	for _, call := range *calls {
		if call.body["business_connection_id"] != nil {
			t.Fatalf("test fallback sent through business connection: %#v", call)
		}
	}
	var notice map[string]any
	for _, call := range *calls {
		if strings.HasSuffix(call.method, "/sendMessage") && call.body["chat_id"] == float64(42) && strings.Contains(call.body["text"].(string), "[тест] ушло бы:") {
			notice = call.body
		}
	}
	if notice == nil {
		t.Fatalf("owner did not receive test fallback: %#v", *calls)
	}
}
