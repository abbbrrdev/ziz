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

func TestOperatorDisplayNameNeverLeaksHandleToOwner(t *testing.T) {
	tickets, err := ticket.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	created, err := tickets.Create(ticket.Ticket{Owner: "wa:1", Summary: "нужна помощь"})
	if err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{}
	a := &app{
		cfg:     &config.Config{OperatorChat: "wa:operators", Operators: map[string]string{"tg:123": "Аня"}},
		log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		tickets: tickets,
	}
	r := router{plugins: []Channel{channel}}
	a.operatorMessage(context.Background(), nil, r, "tg:123", "/take #"+created.ID)
	a.operatorMessage(context.Background(), nil, r, "tg:123", "#"+created.ID+" Уже разбираюсь")

	if len(channel.sent) != 2 {
		t.Fatalf("messages = %v", channel.sent)
	}
	for _, sent := range channel.sent {
		if !strings.Contains(sent, "Аня") || strings.Contains(sent, "tg:123") {
			t.Fatalf("operator identity leaked: %q", sent)
		}
	}
}
