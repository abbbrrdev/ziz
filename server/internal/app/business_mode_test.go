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

func TestCompanySetupRequiresOwnerConfirmation(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	m.setup, err = businessmode.OpenSetup(m.a.cfg.DataDir, m.a.cfg.SecretKey, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"я барбершоп Тест", "Астана", "10-20", "Стрижка — 6000 — 60", "Алия", "вежливо", "@admin", "запись"} {
		if !m.companyOwnerText(context.Background(), 42, 42, text) {
			t.Fatalf("not handled: %s", text)
		}
	}
	if _, ok := m.profiles.Get(42, "connection-1"); ok {
		t.Fatal("saved before confirmation")
	}
	token, ok := m.setup.Token(42, "connection-1")
	if !ok {
		t.Fatal("missing confirmation")
	}
	m.companySetupCallback(context.Background(), telegram.Message{UserID: 77, ChatID: 42, CallbackData: "bs:" + token})
	if _, ok := m.profiles.Get(42, "connection-1"); ok {
		t.Fatal("foreign confirmation succeeded")
	}
	m.companySetupCallback(context.Background(), telegram.Message{UserID: 42, ChatID: 42, CallbackData: "bs:" + token})
	if _, ok := m.profiles.Get(42, "connection-1"); !ok {
		t.Fatal("owner confirmation failed")
	}
}

func TestCompanyBookingTelegramFlow(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	m.booking, err = businessmode.OpenBookingFlow(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	p := businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Schedule: "ежедневно 00:00-23:59", Permission: businessmode.Cancel, Services: []businessmode.Service{{ID: "s", Name: "Стрижка", Price: "6000 ₸", DurationMinutes: 60}}, Staff: []businessmode.Staff{{ID: "a", Name: "Алия"}}}
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	m.a.cfg.BusinessMode = true
	msg := telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 1, UserID: 77, Text: "хочу записаться", Date: time.Now()}
	m.incoming(context.Background(), msg)
	for i := 0; i < 3; i++ {
		body := (*calls)[len(*calls)-1].body
		markup := body["reply_markup"].(map[string]any)
		rows := markup["inline_keyboard"].([]any)
		button := rows[0].([]any)[0].(map[string]any)
		data := button["callback_data"].(string)
		if i == 2 {
			before := len(*calls)
			m.companyBookingCallback(context.Background(), telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, UserID: 78, CallbackID: "foreign", CallbackData: data})
			if len(*calls) != before+1 {
				t.Fatal("foreign callback not rejected")
			}
		}
		m.companyBookingCallback(context.Background(), telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, UserID: 77, CallbackID: "ok", CallbackData: data})
	}
	body := (*calls)[len(*calls)-1].body
	if !strings.Contains(body["text"].(string), "Записали") {
		t.Fatalf("booking not completed: %#v", body)
	}
}
