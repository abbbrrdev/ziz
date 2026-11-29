package app

import (
	"context"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
)

func TestPriceGuardTransfersAndSilences(t *testing.T) {
	h, conn, done := handoffFixture(t)
	defer done()
	p := businessmode.Profile{Services: []businessmode.Service{{Name: "Стрижка", Price: "6000 ₸"}}}
	if businessmode.PriceReplyAllowed(p, "За 3000 сделаю") {
		t.Fatal("unapproved price passed")
	}
	h.priceHandoff(context.Background(), conn, telegram.Message{ChatID: 77, UserID: 77})
	if err := h.send(conn, 77, func() error { t.Fatal("sent after handoff"); return nil }); !errors.Is(err, businessmode.ErrHandedOff) {
		t.Fatal(err)
	}
}
