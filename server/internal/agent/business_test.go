package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
)

type waSender struct{ to, text []string }

func (w *waSender) Send(_ context.Context, to, text string) error {
	w.to, w.text = append(w.to, to), append(w.text, text)
	return nil
}

func TestBookingThroughWhatsApp(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c1", Name: "contact_business", Input: json.RawMessage(
			`{"business":"Хинкальная, Кунаева 10","phone":"+7 701 111 22 33","purpose":"столик на 4, сегодня 19:00, на имя Рауан",
			  "message":"Здравствуйте! Пишу по поручению Рауана — можно столик на 4 человека сегодня на 19:00?"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Написал в Хинкальную, жду ответ 👌"}}},
		// next message: the administrator's answer arrives as a bracketed note
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Есть только 19:30 — берём?"}}},
	}}
	a, _ := newTestAgent(t, llm)
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)

	replies, err := a.Handle(context.Background(), "tg:1", "забронируй Хинкальную на 4 сегодня в 19")
	if err != nil || replies[0] != "Написал в Хинкальную, жду ответ 👌" {
		t.Fatalf("replies=%v err=%v", replies, err)
	}
	if len(wa.to) != 1 || wa.to[0] != "wa:+77713061616" || !strings.Contains(wa.text[0], "+77011112233") {
		t.Fatalf("whatsapp = %v %v", wa.to, wa.text)
	}
	if res := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]; res.IsError || !strings.Contains(res.Content, "chat_id") {
		t.Fatalf("tool result = %+v", res)
	}

	th, ok := svc.Incoming("wa:77713061616@s.whatsapp.net", []string{"+77713061616"}, "Есть только на 19:30")
	if !ok {
		t.Fatal("reply not matched")
	}
	if _, err := a.Handle(context.Background(), "tg:1", "[Заведение «Хинкальная» ответило: «Есть только на 19:30»]"); err != nil {
		t.Fatal(err)
	}
	// the open chat with its messages is part of the system prompt
	sys := llm.reqs[2].System[0].Text
	if !strings.Contains(sys, th.ID) || !strings.Contains(sys, "Есть только на 19:30") || !strings.Contains(sys, "заведение:") {
		t.Fatalf("system prompt lacks the open chat:\n%s", sys)
	}
}

func TestBookingToolsWithoutOutreach(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "contact_business", Input: json.RawMessage(`{"business":"x","phone":"+77011112233","purpose":"x","message":"x"}`)})
	if !res.IsError {
		t.Fatal("contact_business without outreach must fail")
	}
	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "find_places", Input: json.RawMessage(`{"query":"кафе"}`)})
	if !res.IsError || !strings.Contains(res.Content, "не настроен") {
		t.Fatalf("find_places without a key = %+v", res)
	}
}
