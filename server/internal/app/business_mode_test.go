package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func TestCompanyIncomingRequiresProfileAndScopesConnection(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	m.a.cfg.BusinessMode = true
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	msg := telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 9, UserID: 77, Text: "Привет", Date: time.Now()}
	m.incoming(context.Background(), msg)
	if len(*calls) != 1 || (*calls)[0].body["chat_id"] != float64(42) || !strings.Contains((*calls)[0].body["text"].(string), "профиль") {
		t.Fatalf("missing profile: %#v", *calls)
	}
	if err = m.profiles.Put(42, businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.None}); err != nil {
		t.Fatal(err)
	}
	msg.MessageID++
	m.incoming(context.Background(), msg)
	got := (*calls)[len(*calls)-1].body
	if got["chat_id"] != float64(77) || got["business_connection_id"] != "connection-1" {
		t.Fatalf("wrong destination: %#v", got)
	}
	p, _ := m.profiles.Get(42, "connection-1")
	p.Disabled = true
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	n := len(*calls)
	msg.MessageID++
	m.incoming(context.Background(), msg)
	if len(*calls) != n {
		t.Fatal("disabled company replied")
	}
}
