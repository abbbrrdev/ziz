package app

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// TestDispatchSystemNeverJournaledAsOwnerMessage is a regression test for a
// bug where a synthetic system note (a business's WhatsApp reply, a finished
// call, …) got mirrored into the mobile app's journal with Role: "user",
// making it render as if the owner had typed it themselves. dispatch (a real
// incoming message) must still be journaled; dispatchSystem must not.
func TestDispatchSystemNeverJournaledAsOwnerMessage(t *testing.T) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := mobileapi.OpenJournal(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "ок"}
	loc, _ := time.LoadLocation("Asia/Almaty")
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{cfg: &config.Config{AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, mobile: &mobileState{journal: journal}}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var wg sync.WaitGroup
	sender := &fakeSender{}
	d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}

	d.dispatchSystem("tg:1", "tg:1", "[Заведение «Del Papa» ответило в WhatsApp] Это написал администратор, не я.")
	waitForSent(t, sender, 1)

	entries, err := journal.List("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Role == "user" {
			t.Fatalf("dispatchSystem must never journal as the owner's own message, got %+v", e)
		}
	}

	d.dispatch("tg:1", "tg:1", "привет")
	waitForSent(t, sender, 2)

	entries, err = journal.List("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	var sawUser bool
	for _, e := range entries {
		if e.Role == "user" && e.Text == "привет" {
			sawUser = true
		}
	}
	if !sawUser {
		t.Fatalf("dispatch (a real incoming message) must be journaled as the owner's message, got %+v", entries)
	}
}
