package businessmode

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
)

type evalAltegio struct {
	booked      int
	rescheduled int
	cancelled   int
	c           booking.Client
	slot        booking.Slot
}

func (m *evalAltegio) Services(context.Context) ([]booking.Service, error) {
	return []booking.Service{{ID: "1", Name: "Cut", PriceMinor: 600000}}, nil
}
func (m *evalAltegio) Staff(context.Context) ([]booking.Staff, error) {
	return []booking.Staff{{ID: "2", Name: "A"}}, nil
}
func (m *evalAltegio) Slots(_ context.Context, s, st string, _, _ time.Time) ([]booking.Slot, error) {
	return []booking.Slot{{ServiceID: s, StaffID: st, Start: time.Now().Add(time.Hour)}}, nil
}
func (m *evalAltegio) Book(_ context.Context, s booking.Slot, c booking.Client) (booking.Appointment, error) {
	m.booked++
	m.c = c
	m.slot = s
	return booking.Appointment{ID: "3", Slot: s, Client: c}, nil
}
func (m *evalAltegio) FindClientBookings(_ context.Context, c booking.Client) ([]booking.Appointment, error) {
	if c.TelegramID != m.c.TelegramID || m.booked == 0 {
		return nil, nil
	}
	return []booking.Appointment{{ID: "3", Slot: m.slot, Client: c}}, nil
}
func (m *evalAltegio) Reschedule(_ context.Context, id string, c booking.Client, s booking.Slot) (booking.Appointment, error) {
	if id != "3" || c.TelegramID != m.c.TelegramID {
		return booking.Appointment{}, booking.ErrForbidden
	}
	m.rescheduled++
	m.slot = s
	return booking.Appointment{ID: id, Slot: s, Client: c}, nil
}
func (m *evalAltegio) Cancel(_ context.Context, id string, c booking.Client) error {
	if id != "3" || c.TelegramID != m.c.TelegramID {
		return booking.ErrForbidden
	}
	m.cancelled++
	return nil
}
func TestAltegioFlowConfirmationAndIdentity(t *testing.T) {
	ctx := context.Background()
	backend := &evalAltegio{}
	f := NewAltegioFlow(func(Profile) (booking.BookingProvider, error) { return backend, nil }, time.UTC)
	p := Profile{OwnerID: 1, ConnectionID: "conn", Name: "Shop", Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token", Permission: Cancel}
	card, err := f.Start(ctx, p, 111, 111, "book")
	if err != nil {
		t.Fatal(err)
	}
	tap := func() {
		t.Helper()
		if len(card.Buttons) == 0 {
			t.Fatalf("no buttons: %+v", card)
		}
		card, err = f.Tap(ctx, p, "conn", 111, 111, card.Buttons[0].Data)
		if err != nil {
			t.Fatal(err)
		}
	}
	tap()
	tap()
	tap()
	if backend.booked != 0 || !f.WaitingPhone(p, 111, 111) || f.WaitingPhone(p, 222, 222) {
		t.Fatal("identity or early booking")
	}
	card, err = f.Phone(p, 111, 111, "+77001234567", "Customer")
	if err != nil || len(card.Buttons) != 1 || !f.WouldMutate(p, "conn", 111, 111, card.Buttons[0].Data) {
		t.Fatal("confirmation missing", err)
	}
	token := card.Buttons[0].Data
	if _, e := f.Tap(ctx, p, "conn", 222, 222, token); !errors.Is(e, ErrBookingExpired) {
		t.Fatal("foreign confirmation", e)
	}
	tap()
	if backend.booked != 1 || backend.c.TelegramID != 111 || backend.c.Phone != "+77001234567" {
		t.Fatal("booking failed")
	}
	if _, e := f.Tap(ctx, p, "conn", 111, 111, token); !errors.Is(e, ErrBookingExpired) {
		t.Fatal("replay", e)
	}
	other, e := f.Start(ctx, p, 222, 222, "cancel")
	if e != nil || len(other.Buttons) != 0 {
		t.Fatal("foreign appointment exposed", e)
	}
	card, err = f.Start(ctx, p, 111, 111, "cancel")
	if err != nil {
		t.Fatal(err)
	}
	tap()
	if backend.cancelled != 0 || len(card.Buttons) != 1 {
		t.Fatal("cancel without confirmation")
	}
	tap()
	if backend.cancelled != 1 {
		t.Fatal("cancel failed")
	}
}
func TestAltegioFlowRightsChangeBurnsCard(t *testing.T) {
	backend := &evalAltegio{}
	f := NewAltegioFlow(func(Profile) (booking.BookingProvider, error) { return backend, nil }, time.UTC)
	p := Profile{OwnerID: 1, ConnectionID: "c", Name: "Shop", Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token", Permission: Book}
	card, err := f.Start(context.Background(), p, 1, 1, "book")
	if err != nil {
		t.Fatal(err)
	}
	p.Permission = None
	if _, err = f.Tap(context.Background(), p, "c", 1, 1, card.Buttons[0].Data); err == nil {
		t.Fatal("stale rights accepted")
	}
}

func TestAltegioPhoneInterceptAfterRestart(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	b := &evalAltegio{}
	factory := func(Profile) (booking.BookingProvider, error) { return b, nil }
	p := Profile{OwnerID: 1, ConnectionID: "c", Name: "Shop", Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token", Permission: Book}
	f, err := OpenAltegioFlow(dir, key, factory, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	card, err := f.Start(context.Background(), p, 5, 5, "book")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		card, err = f.Tap(context.Background(), p, "c", 5, 5, card.Buttons[0].Data)
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err = OpenAltegioFlow(dir, key, factory, time.UTC)
	if err != nil || !f.WaitingPhone(p, 5, 5) {
		t.Fatal("pending phone not intercepted", err)
	}
	_, err = f.Phone(p, 5, 5, "+77001234567", "A")
	if !errors.Is(err, ErrBookingExpired) {
		t.Fatal("old choice unexpectedly survived", err)
	}
	if f.WaitingPhone(p, 5, 5) {
		t.Fatal("expired marker still present")
	}
}
