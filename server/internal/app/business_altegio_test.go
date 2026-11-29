package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func TestAltegioCustomerPhoneInterceptedBeforeBusinessHistory(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	m.a.cfg.BusinessMode = true
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	p := businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.Book, Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token"}
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	slot := booking.Slot{ServiceID: "1", StaffID: "2", Start: time.Now().Add(24 * time.Hour)}
	backend := booking.NewMock([]booking.Service{{ID: "1", Name: "Cut", Duration: time.Hour}}, []booking.Staff{{ID: "2", Name: "Master"}}, []booking.Slot{slot})
	f := businessmode.NewAltegioFlow(func(businessmode.Profile) (booking.BookingProvider, error) { return backend, nil }, time.UTC)
	m.altegio = &companyAltegio{manager: m, flow: f}
	card, err := f.Start(context.Background(), p, 77, 77, "book")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if len(card.Buttons) == 0 {
			t.Fatal("missing choice")
		}
		card, err = f.Tap(context.Background(), p, p.ConnectionID, 77, 77, card.Buttons[0].Data)
		if err != nil {
			t.Fatal(err)
		}
	}
	m.incoming(context.Background(), telegram.Message{BusinessConnectionID: p.ConnectionID, ChatID: 77, UserID: 77, MessageID: 100, FirstName: "Client", Text: "+77001234567"})
	if len(m.store.History(p.ConnectionID, 77, 10)) != 0 {
		t.Fatal("phone entered business history")
	}
	if f.WaitingPhone(p, 77, 77) {
		t.Fatal("phone was not consumed")
	}
}
func TestAltegioErrorTransfersCustomerAndStopsReplies(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	p := businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.Book, Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token"}
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	m.handoff, err = newCompanyHandoff(m, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	f := businessmode.NewAltegioFlow(func(businessmode.Profile) (booking.BookingProvider, error) { return nil, errors.New("CRM unavailable") }, time.UTC)
	m.altegio = &companyAltegio{manager: m, flow: f}
	conn, _ := m.store.Connection(p.ConnectionID)
	msg := telegram.Message{ChatID: 77, UserID: 77, Text: "хочу записаться"}
	if !m.altegio.start(context.Background(), conn, p, msg, "book") {
		t.Fatal("not handled")
	}
	if !m.handoff.preflight(context.Background(), conn, msg) {
		t.Fatal("error did not hand off")
	}
	if err = m.handoff.send(conn, 77, func() error { t.Fatal("response after handoff"); return nil }); !errors.Is(err, businessmode.ErrHandedOff) {
		t.Fatal("not silenced", err)
	}
}

func TestAltegioOwnerTokenNeverEchoedOrSavedBeforeConfirm(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.profiles.Put(42, businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.Book}); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/locations/12/appointments":
			w.Write([]byte(`{"success":true,"data":[]}`))
		case "/book_services/12":
			w.Write([]byte(`{"success":true,"data":{"services":[{"id":1,"title":"Cut"}]}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	setup, err := businessmode.NewAltegioSetup(m.profiles, "partner", api.URL, api.Client(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	a := &companyAltegio{manager: m, setup: setup}
	ctx := context.Background()
	for _, text := range []string{"подключи altegio", "12", "sensitive-secret"} {
		if !a.ownerText(ctx, 42, 42, text) {
			t.Fatal("setup message was not intercepted")
		}
	}
	p, _ := m.profiles.Get(42, "connection-1")
	if p.AltegioToken != "" {
		t.Fatal("token saved before confirmation")
	}
	for _, call := range *calls {
		if strings.Contains(fmt.Sprint(call.body), "sensitive-secret") {
			t.Fatal("token echoed")
		}
	}
}

func TestAltegioTestModeDoesNotMutateCRM(t *testing.T) {
	m, _, cleanup := newTelegramBusinessTest(t, "test", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	p := businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.Book, Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token"}
	if err = m.profiles.Put(42, p); err != nil {
		t.Fatal(err)
	}
	m.handoff, err = newCompanyHandoff(m, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	slot := booking.Slot{ServiceID: "1", StaffID: "2", Start: time.Now().Add(24 * time.Hour)}
	backend := booking.NewMock([]booking.Service{{ID: "1", Name: "Cut", Duration: time.Hour}}, []booking.Staff{{ID: "2", Name: "Master"}}, []booking.Slot{slot})
	f := businessmode.NewAltegioFlow(func(businessmode.Profile) (booking.BookingProvider, error) { return backend, nil }, time.UTC)
	m.altegio = &companyAltegio{manager: m, flow: f}
	ctx := context.Background()
	card, err := f.Start(ctx, p, 77, 77, "book")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		card, err = f.Tap(ctx, p, p.ConnectionID, 77, 77, card.Buttons[0].Data)
		if err != nil {
			t.Fatal(err)
		}
	}
	card, err = f.Phone(p, 77, 77, "+77001234567", "Client")
	if err != nil {
		t.Fatal(err)
	}
	m.altegio.callback(ctx, telegram.Message{BusinessConnectionID: p.ConnectionID, ChatID: 77, UserID: 77, CallbackID: "callback", CallbackData: card.Buttons[0].Data})
	found, err := backend.FindClientBookings(ctx, booking.Client{TelegramID: 77})
	if err != nil || len(found) != 0 {
		t.Fatal("test mode changed CRM", err)
	}
	conn, _ := m.store.Connection(p.ConnectionID)
	if !m.handoff.preflight(ctx, conn, telegram.Message{ChatID: 77, UserID: 77}) {
		t.Fatal("test-mode rejection not handed off")
	}
}
