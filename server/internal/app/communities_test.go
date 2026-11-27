package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/ticket"
)

func newCommunityTestSetup(t *testing.T, tgHandler http.HandlerFunc) (*communityManager, *app) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	commStore, err := communities.Open(t.TempDir(), testKey, []string{"футбол", "бег"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	ticketStore, err := ticket.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, tickets: ticketStore}
	var r router
	if tgHandler != nil {
		srv := httptest.NewServer(tgHandler)
		t.Cleanup(srv.Close)
		tg := telegram.New("TOKEN", log)
		tg.BaseURL = srv.URL
		r = router{tg: tg}
	}
	return newCommunityManager(a, commStore, r), a
}

func TestCreateAttachesInviteLinkWhenBotIsAdmin(t *testing.T) {
	m, _ := newCommunityTestSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true,"result":{"invite_link":"https://t.me/+abc123"}}`))
	})
	c, err := m.Create(context.Background(), "tg:1", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if c.InviteLink != "https://t.me/+abc123" {
		t.Fatalf("invite link not attached: %+v", c)
	}
}

func TestCreateLeavesInviteLinkEmptyWhenBotNotAdmin(t *testing.T) {
	m, _ := newCommunityTestSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: not enough rights to manage chat invite link"}`))
	})
	c, err := m.Create(context.Background(), "tg:1", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true)
	if err != nil {
		t.Fatalf("Create itself must still succeed: %v", err)
	}
	if c.InviteLink != "" {
		t.Fatalf("must not invent a link: %+v", c)
	}
}

func TestCreateRequiresGroup(t *testing.T) {
	m, _ := newCommunityTestSetup(t, nil)
	if _, err := m.Create(context.Background(), "tg:1", nil, "футбол", "Астана", "x", "", "", true); err == nil {
		t.Fatal("want an error without a group")
	}
}

func TestFindDelegatesToStore(t *testing.T) {
	m, _ := newCommunityTestSetup(t, nil)
	if _, err := m.Create(context.Background(), "tg:1", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true); err != nil {
		t.Fatal(err)
	}
	if got := m.Find(context.Background(), "футбол", "Астана"); len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestByGroupDelegatesToStore(t *testing.T) {
	m, _ := newCommunityTestSetup(t, nil)
	if _, err := m.Create(context.Background(), "tg:1", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true); err != nil {
		t.Fatal(err)
	}
	c, ok := m.ByGroup(context.Background(), "tgg:1")
	if !ok || c.GroupID != "tgg:1" {
		t.Fatalf("unexpected: %+v, %v", c, ok)
	}
}

func TestReportFilesTicketWithoutPersonalData(t *testing.T) {
	m, a := newCommunityTestSetup(t, nil)
	c, err := m.Create(context.Background(), "tg:owner", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Report(context.Background(), "tg:complainer", c.ID, "там продают билеты в обход оплаты"); err != nil {
		t.Fatal(err)
	}
	tk, ok := a.tickets.OpenFor("tg:complainer")
	if !ok {
		t.Fatal("want a ticket opened for the complainant")
	}
	if !strings.Contains(tk.Summary, "Футбол Астана") {
		t.Fatalf("summary should name the community: %q", tk.Summary)
	}
	for _, forbidden := range []string{"tg:owner", "+7", "@"} {
		if strings.Contains(tk.Summary, forbidden) || strings.Contains(tk.Context, forbidden) {
			t.Fatalf("ticket must never carry the owner's handle or contact info: summary=%q context=%q", tk.Summary, tk.Context)
		}
	}
}

func TestReportDedupsAndHidesAtThreshold(t *testing.T) {
	m, _ := newCommunityTestSetup(t, nil)
	c, err := m.Create(context.Background(), "tg:owner", &group.Message{GroupID: "tgg:1"}, "футбол", "Астана", "Футбол Астана", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Report(context.Background(), "tg:a", c.ID, "спам"); err != nil {
		t.Fatal(err)
	}
	if err := m.Report(context.Background(), "tg:b", c.ID, "спам"); err != nil {
		t.Fatal(err)
	}
	if got := m.Find(context.Background(), "футбол", "Астана"); len(got) != 0 {
		t.Fatalf("threshold of 2 distinct complainants must hide the community: %+v", got)
	}
}
