package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/mobileapi"
)

type proactiveModel struct{ onCall func() }

func (m *proactiveModel) Create(_ context.Context, _ claude.Request) (*claude.Response, error) {
	if m.onCall != nil {
		m.onCall()
	}
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: "Привет"}}}, nil
}
func TestHeroesProactivePushAndOptOut(t *testing.T) {
	for _, disable := range []bool{false, true} {
		t.Run(map[bool]string{false: "push", true: "opt out while generating"}[disable], func(t *testing.T) {
			dir := t.TempDir()
			key := make([]byte, 32)
			hs, err := heroes.OpenStore(dir, key)
			if err != nil {
				t.Fatal(err)
			}
			loc, err := time.LoadLocation("Asia/Almaty")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 1, 2, 12, 0, 0, 0, loc)
			hs.SetClock(func() time.Time { return now })
			h, err := hs.Create("owner", heroes.Hero{Name: "Hero", Visibility: "me", WritesFirst: true})
			if err != nil {
				t.Fatal(err)
			}
			if err = hs.AppendMessage("owner", h.ID, heroes.Message{Role: "user", Text: "hello"}); err != nil {
				t.Fatal(err)
			}
			ps, err := mobileapi.OpenPushStore(dir, key)
			if err != nil {
				t.Fatal(err)
			}
			if err = ps.Register("owner", "ExpoPushToken[token]", "ios"); err != nil {
				t.Fatal(err)
			}
			sender := &fakePushSender{}
			model := &proactiveModel{}
			if disable {
				model.onCall = func() {
					if err := hs.SetInitiative("owner", h.ID, false); err != nil {
						t.Error(err)
					}
				}
			}
			a := &app{mobile: &mobileState{heroes: hs, heroesLLM: model, pushMgr: &mobileapi.PushManager{Store: ps, Sender: sender, PerHour: 20}}}
			a.runHeroesProactive(context.Background())
			if disable {
				if len(sender.calls) != 0 {
					t.Fatal("sent after opt out")
				}
				history, err := hs.History("owner", h.ID)
				if err != nil || len(history) != 1 || history[0].Role != "user" {
					t.Fatalf("unexpected history after opt out: %v, %v", history, err)
				}
				return
			}
			if len(sender.calls) != 1 || len(sender.calls[0]) != 1 {
				t.Fatal("push missing")
			}
			if sender.calls[0][0].Data["chatId"] != "hero-"+h.ID {
				t.Fatal("wrong chat")
			}
			a.runHeroesProactive(context.Background())
			if len(sender.calls) != 1 {
				t.Fatal("duplicate push")
			}
		})
	}
}

func TestHeroesProactiveWithoutPush(t *testing.T) {
	hs, err := heroes.OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, loc)
	hs.SetClock(func() time.Time { return now })
	h, err := hs.Create("owner", heroes.Hero{Name: "Hero", Visibility: "me", WritesFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = hs.AppendMessage("owner", h.ID, heroes.Message{Role: "user", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	a := &app{mobile: &mobileState{heroes: hs, heroesLLM: &proactiveModel{}}}
	a.runHeroesProactive(context.Background())
	history, err := hs.History("owner", h.ID)
	if err != nil || len(history) != 2 || history[1].Role != "assistant" {
		t.Fatalf("message not saved: %v, %v", history, err)
	}
}
