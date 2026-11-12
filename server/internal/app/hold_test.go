package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/voice"
)

func TestLoadAndFindCallcenters(t *testing.T) {
	dir := t.TempDir()
	list := []callcenter{{Name: "Kaspi", Phone: "+77271234567", Aliases: []string{"каспи"}}}
	b, _ := json.Marshal(list)
	if err := os.WriteFile(filepath.Join(dir, "callcenters.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	got := loadCallcenters(dir, log)
	if len(got) != 1 || got[0].Phone != "+77271234567" {
		t.Fatalf("loaded %+v", got)
	}
	if cc, ok := findCallcenter(got, "дозвонись в каспи"); !ok || cc.Phone != "+77271234567" {
		t.Fatalf("find = %+v %v", cc, ok)
	}
	if _, ok := findCallcenter(got, "Halyk"); ok {
		t.Fatal("unknown name must not match")
	}
	if missing := loadCallcenters(t.TempDir(), log); missing != nil {
		t.Fatalf("missing file must be an empty list: %+v", missing)
	}
}

// TestHoldEventsDrivePlanAndChat replays the hold call's progress events and
// checks the deal's plan steps light up in order, the person is pinged the
// moment an operator answers, and the final event runs Advance so the model
// wraps the deal up.
func TestHoldEventsDrivePlanAndChat(t *testing.T) {
	llm := &taskScriptedLLM{advanceTo: "Готово: соединил тебя с оператором Kaspi 🎉", chatReply: "ок"}
	a, _, tasks, d, sender := newTaskTestApp(t, llm)

	deal, err := tasks.CreateHold("tg:1", "Дозвониться в «Kaspi»: блокировка карты", agent.HoldPlan())
	if err != nil {
		t.Fatal(err)
	}
	req := voice.HoldRequest{Owner: "tg:1", Business: "Kaspi", Ref: deal.ID}
	ctx := context.Background()

	stepDone := func(want ...bool) {
		t.Helper()
		got, _ := tasks.Get(deal.ID)
		for i, w := range want {
			if got.Plan[i].Done != w {
				t.Fatalf("plan after event: %+v, want done=%v", got.Plan, want)
			}
		}
	}
	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "answered"})
	stepDone(true, false, false, false)
	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "menu", Detail: "2"})
	stepDone(true, false, false, false)
	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "waiting", Waited: 12 * time.Minute})
	stepDone(true, true, false, false)
	if got, _ := tasks.Get(deal.ID); !strings.Contains(got.Notes[len(got.Notes)-1].Text, "12m") {
		t.Fatalf("waiting note missing: %+v", got.Notes)
	}

	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "operator"})
	stepDone(true, true, true, false)
	sent := waitForSent(t, sender, 1)
	if !strings.Contains(sent[0], "возьми трубку") {
		t.Fatalf("operator ping = %v", sent)
	}

	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "bridged"})
	stepDone(true, true, true, true)

	a.onHoldEvent(ctx, d, req, voice.HoldEvent{Stage: "done", Status: voice.HoldConnected,
		Detail: "соединил с оператором; разговор завершён", Waited: 14 * time.Minute})
	sent = waitForSent(t, sender, 2)
	if !strings.Contains(sent[1], "соединил тебя с оператором") {
		t.Fatalf("final advance reply = %v", sent)
	}
	llm.mu.Lock()
	last := llm.reqs[len(llm.reqs)-1]
	llm.mu.Unlock()
	prompt := last.Messages[len(last.Messages)-1].Content[0].Text
	if !strings.Contains(prompt, "connected") || !strings.Contains(prompt, "Kaspi") {
		t.Fatalf("advance event = %q", prompt)
	}
}

// TestHoldDailyLimit: the per-day cap counts holds separately from ordinary
// calls and resets with the local date.
func TestHoldDailyLimit(t *testing.T) {
	llm := &taskScriptedLLM{}
	a, _, _, _, _ := newTaskTestApp(t, llm)
	a.cfg.HoldPerDay = 2
	for range 2 {
		if !a.allowHold("tg:1") {
			t.Fatal("under the limit must be allowed")
		}
		a.markHoldSent("tg:1")
	}
	if a.allowHold("tg:1") {
		t.Fatal("over the limit must be refused")
	}
	if !a.allowHold("tg:2") {
		t.Fatal("the limit is per person")
	}
	// ordinary calls are not consumed by holds
	if !a.allowCall("tg:1") {
		t.Fatal("hold limit must not consume the ordinary call limit")
	}
}
