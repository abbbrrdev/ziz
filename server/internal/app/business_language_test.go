package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func TestCompanyKazakhBookingUsesMessageLanguageOnCallbacks(t *testing.T) {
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
	p := businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Schedule: "ежедневно 00:00-23:59", Permission: businessmode.Cancel, Services: []businessmode.Service{{ID: "s", Name: "Шаш қию", Price: "6000 ₸", DurationMinutes: 60}}, Staff: []businessmode.Staff{{ID: "a", Name: "Алия"}}}
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	m.a.cfg.BusinessMode = true
	msg := telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, MessageID: 1, UserID: 77, LanguageCode: "ru", Text: "жазылғым келеді", Date: time.Now()}
	m.incoming(context.Background(), msg)
	body := (*calls)[len(*calls)-1].body
	if !strings.Contains(body["text"].(string), "Қызметті таңдаңыз") {
		t.Fatalf("wrong client language: %#v", body)
	}
	markup := body["reply_markup"].(map[string]any)
	rows := markup["inline_keyboard"].([]any)
	button := rows[0].([]any)[0].(map[string]any)
	m.companyBookingCallback(context.Background(), telegram.Message{BusinessConnectionID: "connection-1", ChatID: 77, UserID: 77, LanguageCode: "ru", CallbackID: "ok", CallbackData: button["callback_data"].(string)})
	body = (*calls)[len(*calls)-1].body
	if !strings.Contains(body["text"].(string), "Бос уақытты таңдаңыз") {
		t.Fatalf("callback lost language: %#v", body)
	}
}
func TestCompanyReportLanguage(t *testing.T) {
	r := businessmode.DailyReport{Date: "2026-11-29", Dialogues: 2}
	if s := companyReportText(r, "kk"); !strings.Contains(s, "Диалогтар: 2") {
		t.Fatalf("report %q", s)
	}
	if s := companyReportText(r, "en"); !strings.Contains(s, "Conversations: 2") {
		t.Fatalf("report %q", s)
	}
}
