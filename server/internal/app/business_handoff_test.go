package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func handoffFixture(t *testing.T) (*companyHandoff, business.Connection, func()) {
	t.Helper()
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	p, err := businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Put(42, businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.None}); err != nil {
		t.Fatal(err)
	}
	h, err := newCompanyHandoff(m, p)
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := m.store.Connection("connection-1")
	return h, conn, cleanup
}
func TestCompanyHandoffSilenceAndAuthorizedResume(t *testing.T) {
	h, conn, cleanup := handoffFixture(t)
	defer cleanup()
	ctx := context.Background()
	msg := telegram.Message{ChatID: 77, UserID: 77, Text: "Позовите администратора"}
	if !h.preflight(ctx, conn, msg) {
		t.Fatal("did not escalate")
	}
	if err := h.send(conn, 77, func() error { t.Fatal("sent while handed off"); return nil }); !errors.Is(err, businessmode.ErrHandedOff) {
		t.Fatal(err)
	}
	if !h.preflight(ctx, conn, telegram.Message{ChatID: 77, UserID: 77, Text: "ещё вопрос"}) {
		t.Fatal("did not remain silent")
	}
	if h.ownerText(conn, telegram.Message{ChatID: 77, UserID: 77, Text: "отдай Ziz"}) {
		t.Fatal("customer resumed")
	}
	if err := h.send(conn, 77, func() error { return nil }); !errors.Is(err, businessmode.ErrHandedOff) {
		t.Fatal(err)
	}
	if !h.ownerText(conn, telegram.Message{ChatID: 77, UserID: 42, Text: "отдай Ziz"}) {
		t.Fatal("owner command ignored")
	}
	if err := h.send(conn, 77, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}
func TestCompanyHandoffUnrecognizedAndLowConfidence(t *testing.T) {
	h, conn, cleanup := handoffFixture(t)
	defer cleanup()
	ctx := context.Background()
	msg := telegram.Message{ChatID: 77, UserID: 77}
	if h.outcome(ctx, conn, msg, false, false) {
		t.Fatal("first unrecognized escalated")
	}
	if h.outcome(ctx, conn, msg, true, false) {
		t.Fatal("understood escalated")
	}
	if h.outcome(ctx, conn, msg, false, false) {
		t.Fatal("counter did not reset")
	}
	if !h.outcome(ctx, conn, msg, false, false) {
		t.Fatal("second unrecognized not escalated")
	}
	msg.ChatID = 78
	msg.UserID = 78
	if !h.outcome(ctx, conn, msg, true, true) {
		t.Fatal("low confidence not escalated")
	}
}
func TestCompanyHandoffBlocksStaleSend(t *testing.T) {
	h, conn, cleanup := handoffFixture(t)
	defer cleanup()
	entered := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = h.send(conn, 77, func() error { close(entered); <-release; return nil }) }()
	<-entered
	done := make(chan struct{})
	go func() {
		h.preflight(context.Background(), conn, telegram.Message{ChatID: 77, UserID: 77, Text: "жалоба"})
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("handoff raced ongoing send")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	<-done
	if err := h.send(conn, 77, func() error { t.Fatal("stale response sent"); return nil }); !errors.Is(err, businessmode.ErrHandedOff) {
		t.Fatal(err)
	}
}

func TestCompanyHandoffNotifiesOwnerAndRespectsTestRouting(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "test", "", true)
	defer cleanup()
	p, err := businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Put(42, businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.None}); err != nil {
		t.Fatal(err)
	}
	h, err := newCompanyHandoff(m, p)
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := m.store.Connection("connection-1")
	if !h.preflight(context.Background(), conn, telegram.Message{ChatID: 77, UserID: 77, Text: "жалоба"}) {
		t.Fatal("no escalation")
	}
	if len(*calls) != 2 {
		t.Fatalf("expected simulated reply and owner notification: %d", len(*calls))
	}
	for _, c := range *calls {
		if c.body["chat_id"] != float64(42) || c.body["business_connection_id"] != nil {
			t.Fatal("test mode reached client")
		}
	}
	markup, ok := (*calls)[1].body["reply_markup"].(map[string]any)
	if !ok || markup["inline_keyboard"] == nil {
		t.Fatal("owner notification missing link")
	}
}
