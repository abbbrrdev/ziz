package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func TestDeleteCompanyConfirmedOwnerAndScoped(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	m.connection(&telegram.BusinessConnection{ID: "connection-2", UserID: 43, UserChatID: 43, CanReply: true, Enabled: true})
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []businessmode.Profile{{OwnerID: 42, ConnectionID: "connection-1", Name: "One", Permission: businessmode.None}, {OwnerID: 43, ConnectionID: "connection-2", Name: "Two", Permission: businessmode.None}} {
		if err = m.profiles.Put(p.OwnerID, p); err != nil {
			t.Fatal(err)
		}
	}
	m.setup, err = businessmode.OpenSetup(m.a.cfg.DataDir, m.a.cfg.SecretKey, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	m.booking, err = businessmode.OpenBookingFlow(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	m.reports, err = businessmode.OpenReports(m.a.cfg.DataDir, m.a.cfg.SecretKey, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	m.handoff, err = newCompanyHandoff(m, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"connection-1", "connection-2"} {
		if err = m.store.PutMessage(business.Message{ConnectionID: c, ChatID: 77, ID: 1, Text: "client", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err = m.reports.Record(42, "connection-1", 77, "book", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = m.reports.Record(43, "connection-2", 77, "book", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	d := newCompanyDeletion(m)
	if !d.ownerText(context.Background(), 42, 42, "удали компанию") {
		t.Fatal("command ignored")
	}
	if _, ok := m.profiles.Get(42, "connection-1"); !ok {
		t.Fatal("deleted before confirmation")
	}
	var token string
	for k := range d.requests {
		token = k
	}
	d.callback(context.Background(), telegram.Message{UserID: 43, ChatID: 43, CallbackData: "bd:" + token})
	if _, ok := m.profiles.Get(42, "connection-1"); !ok {
		t.Fatal("foreign user deleted")
	}
	d.callback(context.Background(), telegram.Message{UserID: 42, ChatID: 42, CallbackData: "bd:" + token})
	if _, ok := m.profiles.Get(42, "connection-1"); ok {
		t.Fatal("profile survived")
	}
	if _, ok := m.profiles.Get(43, "connection-2"); !ok {
		t.Fatal("other profile deleted")
	}
	if n := len(m.store.History("connection-1", 77, 0)); n != 0 {
		t.Fatal("old messages remain", n)
	}
	if n := len(m.store.History("connection-2", 77, 0)); n != 1 {
		t.Fatal("other messages deleted", n)
	}
	if _, ok := m.store.Connection("connection-1"); !ok {
		t.Fatal("telegram connection lost")
	}
}
