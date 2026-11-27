package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/ticket"
)

func TestRouteTicketOwnerRatesClosedTicket(t *testing.T) {
	tickets, err := ticket.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	created, err := tickets.Create(ticket.Ticket{Owner: "wa:owner", Summary: "помощь"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tickets.Take(created.ID, "tg:operator"); err != nil {
		t.Fatal(err)
	}
	if _, err = tickets.Close(created.ID, ticket.StatusDone, "готово"); err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), tickets: tickets}
	r := router{plugins: []Channel{channel}}
	if !a.routeTicketOwner(context.Background(), r, "wa:owner", "/rate "+created.ID+" 5") {
		t.Fatal("closed ticket rating was not routed")
	}
	got, err := tickets.Get(created.ID)
	if err != nil || got.Rating != 5 {
		t.Fatalf("rating = %+v, %v", got, err)
	}
	if len(channel.sent) != 1 || !strings.Contains(channel.sent[0], "Спасибо") {
		t.Fatalf("rating reply = %v", channel.sent)
	}

	if !a.routeTicketOwner(context.Background(), r, "wa:stranger", "/rate "+created.ID+" 1") {
		t.Fatal("foreign rating should receive an error")
	}
	if got, _ = tickets.Get(created.ID); got.Rating != 5 {
		t.Fatalf("foreign owner changed rating: %+v", got)
	}
	if strings.Contains(channel.sent[len(channel.sent)-1], "Спасибо") {
		t.Fatalf("foreign rating received success: %v", channel.sent)
	}
}
