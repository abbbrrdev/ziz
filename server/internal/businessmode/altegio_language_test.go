package businessmode

import (
	"context"
	"github.com/rauan/ziz/internal/business/booking"
	"strings"
	"testing"
	"time"
)

func TestAltegioKazakhPersistsThroughPhoneAndConfirmation(t *testing.T) {
	ctx := context.Background()
	backend := &evalAltegio{}
	f := NewAltegioFlow(func(Profile) (booking.BookingProvider, error) { return backend, nil }, time.UTC)
	p := Profile{OwnerID: 1, ConnectionID: "conn", Name: "Shop", Provider: "altegio", AltegioCompanyID: "12", AltegioToken: "token", Permission: Book}
	card, err := f.Start(ctx, p, 111, 111, "book", "kk")
	if err != nil || !strings.Contains(card.Text, "Қызметті") {
		t.Fatalf("service: %#v %v", card, err)
	}
	for i := 0; i < 3; i++ {
		card, err = f.Tap(ctx, p, "conn", 111, 111, card.Buttons[0].Data)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(card.Text, "телефон") {
		t.Fatalf("phone: %#v", card)
	}
	card, err = f.Phone(p, 111, 111, "+77001234567", "Client")
	if err != nil || len(card.Buttons) != 1 || card.Buttons[0].Text != "Растау" {
		t.Fatalf("confirm: %#v %v", card, err)
	}
	card, err = f.Tap(ctx, p, "conn", 111, 111, card.Buttons[0].Data)
	if err != nil || !strings.Contains(card.Text, "жазылдыңыз") {
		t.Fatalf("booked: %#v %v", card, err)
	}
}
