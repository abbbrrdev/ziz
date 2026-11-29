package businessmode

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
)

func bookingProfile() Profile {
	return Profile{OwnerID: 1, ConnectionID: "company-a", Name: "Salon", Schedule: "ежедневно 10:00-18:00", Services: []Service{{ID: "cut", Name: "Стрижка", Price: "6000 ₸", DurationMinutes: 60}}, Staff: []Staff{{ID: "master", Name: "Алия"}}, Permission: Cancel}
}
func tapFirst(t *testing.T, f *BookingFlow, p Profile, user int64, card BookingCard) BookingCard {
	t.Helper()
	if len(card.Buttons) == 0 {
		t.Fatalf("no buttons: %+v", card)
	}
	next, err := f.Tap(context.Background(), p, p.ConnectionID, user, user, card.Buttons[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	return next
}
func TestBookingFlowEndToEndAndIsolation(t *testing.T) {
	ctx := context.Background()
	f := NewBookingFlow()
	f.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	p := bookingProfile()
	card, err := f.Start(ctx, p, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	token := card.Buttons[0].Data
	if _, err = f.Tap(ctx, p, p.ConnectionID, 11, 11, token); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("another user: %v", err)
	}
	q := p
	q.OwnerID = 2
	q.ConnectionID = "company-b"
	if _, err = f.Tap(ctx, q, q.ConnectionID, 10, 10, token); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("another company: %v", err)
	}
	card = tapFirst(t, f, p, 10, card)
	card = tapFirst(t, f, p, 10, card)
	confirm := card.Buttons[0].Data
	card = tapFirst(t, f, p, 10, card)
	if card.Text == "" {
		t.Fatal("empty result")
	}
	if _, err = f.Tap(ctx, p, p.ConnectionID, 10, 10, confirm); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("replay: %v", err)
	}
	foreign, err := f.Manage(ctx, p, 11, 11, "cancel")
	if err != nil || len(foreign.Buttons) != 0 {
		t.Fatalf("foreign bookings: %+v %v", foreign, err)
	}
	manage, err := f.Manage(ctx, p, 10, 10, "reschedule")
	if err != nil {
		t.Fatal(err)
	}
	manage = tapFirst(t, f, p, 10, manage)
	manage = tapFirst(t, f, p, 10, manage)
	manage = tapFirst(t, f, p, 10, manage)
	if manage.Text == "" {
		t.Fatal("no reschedule result")
	}
	manage, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil {
		t.Fatal(err)
	}
	manage = tapFirst(t, f, p, 10, manage)
	manage = tapFirst(t, f, p, 10, manage)
	if manage.Text != "Запись отменена." {
		t.Fatalf("cancel: %+v", manage)
	}
	manage, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(manage.Buttons) != 0 {
		t.Fatalf("booking survived cancellation: %+v %v", manage, err)
	}
}
func TestBookingPermissionsAndSchedule(t *testing.T) {
	ctx := context.Background()
	f := NewBookingFlow()
	p := bookingProfile()
	p.Permission = None
	if _, err := f.Start(ctx, p, 1, 1); !errors.Is(err, booking.ErrForbidden) {
		t.Fatalf("book rights: %v", err)
	}
	p.Permission = Book
	card, err := f.Start(ctx, p, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	p.Permission = None
	if _, err = f.Tap(ctx, p, p.ConnectionID, 1, 1, card.Buttons[0].Data); !errors.Is(err, booking.ErrForbidden) {
		t.Fatalf("revoked rights: %v", err)
	}
	p.Permission = Book
	if _, err = f.Manage(ctx, p, 1, 1, "cancel"); !errors.Is(err, booking.ErrForbidden) {
		t.Fatalf("cancel rights: %v", err)
	}
	p.Schedule = "неизвестно"
	if _, err = NewBookingFlow().Start(ctx, p, 1, 1); err == nil {
		t.Fatal("invented working hours")
	}
}

func TestBookingPersistsEncryptedAndPriceChange(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	key := []byte("01234567890123456789012345678901")
	f, err := OpenBookingFlow(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return now }
	p := bookingProfile()
	card, err := f.Start(ctx, p, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 10, card)
	slotText := card.Buttons[0].Text
	card = tapFirst(t, f, p, 10, card)
	_ = tapFirst(t, f, p, 10, card)
	p.Services[0].Price = "7000 ₸"
	if _, err = f.Start(ctx, p, 20, 20); err != nil {
		t.Fatalf("price change: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "business_bookings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("TelegramID")) || bytes.Contains(raw, []byte("company-a")) {
		t.Fatal("plaintext ledger")
	}
	f, err = OpenBookingFlow(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	f.now = func() time.Time { return now }
	my, err := f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(my.Buttons) != 1 {
		t.Fatalf("restart lost booking %+v %v", my, err)
	}
	other, err := f.Start(ctx, p, 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	other = tapFirst(t, f, p, 20, other)
	for _, b := range other.Buttons {
		if b.Text == slotText {
			t.Fatal("booked slot offered after restart")
		}
	}
	if err = f.DeleteCompany(p.ConnectionID); err != nil {
		t.Fatal(err)
	}
	f, err = OpenBookingFlow(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	f.now = func() time.Time { return now }
	my, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(my.Buttons) != 0 {
		t.Fatalf("company data survived delete %+v %v", my, err)
	}
}

func TestPriceChangeRequiresNewConfirmation(t *testing.T) {
	ctx := context.Background()
	f := NewBookingFlow()
	p := bookingProfile()
	card, err := f.Start(ctx, p, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 10, card)
	card = tapFirst(t, f, p, 10, card)
	p.Services[0].Price = "7000"
	if _, err = f.Tap(ctx, p, p.ConnectionID, 10, 10, card.Buttons[0].Data); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("stale price confirmation accepted: %v", err)
	}
}

func TestBookingHorizonRefreshAndPastJournal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	key := []byte("01234567890123456789012345678901")
	f, err := OpenBookingFlow(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 59, 0, 0, time.UTC)
	f.now = func() time.Time { return now }
	p := bookingProfile()
	// 17:59 Almaty: the first available slot belongs to the next day.
	card, err := f.Start(ctx, p, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 10, card)
	bookedLabel := card.Buttons[0].Text
	card = tapFirst(t, f, p, 10, card)
	_ = tapFirst(t, f, p, 10, card)
	stale, err := f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(stale.Buttons) != 1 {
		t.Fatalf("missing booking: %+v %v", stale, err)
	}
	now = time.Date(2026, 1, 1, 19, 1, 0, 0, time.UTC) // 00:01 Almaty, next day
	card, err = f.Start(ctx, p, 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 20, card)
	for _, b := range card.Buttons {
		if b.Text == bookedLabel {
			t.Fatal("booked slot offered after horizon refresh")
		}
	}
	if _, err = f.Tap(ctx, p, p.ConnectionID, 10, 10, stale.Buttons[0].Data); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("old callback accepted after refresh: %v", err)
	}
	manage, err := f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(manage.Buttons) != 1 {
		t.Fatalf("future booking lost on refresh: %+v %v", manage, err)
	}
	now = now.AddDate(0, 0, 15)
	manage, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(manage.Buttons) != 0 {
		t.Fatalf("past booking offered: %+v %v", manage, err)
	}
	card, err = f.Start(ctx, p, 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 20, card)
	if len(card.Buttons) == 0 {
		t.Fatal("horizon did not advance after 15 days")
	}
	if len(f.ledger[p.ConnectionID].Appointments) != 1 {
		t.Fatal("past booking removed from in-memory journal")
	}
	f, err = OpenBookingFlow(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	f.now = func() time.Time { return now }
	if len(f.ledger[p.ConnectionID].Appointments) != 1 {
		t.Fatal("past booking removed from encrypted journal")
	}
	manage, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil || len(manage.Buttons) != 0 {
		t.Fatalf("past booking offered after restart: %+v %v", manage, err)
	}
}

func TestPastBookingCannotBeCanceledViaOldCard(t *testing.T) {
	ctx := context.Background()
	f := NewBookingFlow()
	now := time.Date(2026, 1, 1, 4, 55, 0, 0, time.UTC)
	f.now = func() time.Time { return now }
	p := bookingProfile()
	card, err := f.Start(ctx, p, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 10, card)
	card = tapFirst(t, f, p, 10, card)
	_ = tapFirst(t, f, p, 10, card)
	card, err = f.Manage(ctx, p, 10, 10, "cancel")
	if err != nil {
		t.Fatal(err)
	}
	card = tapFirst(t, f, p, 10, card)
	now = now.Add(6 * time.Minute)
	if _, err = f.Tap(ctx, p, p.ConnectionID, 10, 10, card.Buttons[0].Data); !errors.Is(err, ErrBookingExpired) {
		t.Fatalf("past cancellation accepted: %v", err)
	}
	if len(f.ledger[p.ConnectionID].Appointments) != 1 {
		t.Fatal("past booking removed")
	}
}
