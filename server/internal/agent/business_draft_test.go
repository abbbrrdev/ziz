package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/claude"
)

func TestDraftBusinessReplyUsesPrivateWindowWithoutSavingIt(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Буду через пять минут"}}}}}
	a, st := newTestAgent(t, llm)
	if err := st.Remember("tg:1", "Пишу коротко и на ты"); err != nil {
		t.Fatal(err)
	}
	draft, err := a.DraftBusinessReply(context.Background(), "tg:1", []business.Message{
		{Text: "Ты где?", At: time.Now()},
		{Text: "Скоро буду", Outgoing: true, At: time.Now()},
	})
	if err != nil || draft != "Буду через пять минут" {
		t.Fatalf("draft=%q err=%v", draft, err)
	}
	if history := st.User("tg:1", 0).History; len(history) != 0 {
		t.Fatalf("business text leaked into regular history: %#v", history)
	}
	req := llm.reqs[0]
	if len(req.Tools) != 0 || !strings.Contains(req.Messages[0].Content[0].Text, "Ты где?") || !strings.Contains(req.Messages[0].Content[0].Text, "Пишу коротко") {
		t.Fatalf("draft request = %#v", req)
	}
}
