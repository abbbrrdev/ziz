package agent

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/store"
)

// scriptedLLM returns canned responses and records requests.
type scriptedLLM struct {
	resps []*claude.Response
	reqs  []claude.Request
}

func (s *scriptedLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	s.reqs = append(s.reqs, r)
	resp := s.resps[0]
	s.resps = s.resps[1:]
	return resp, nil
}

func newTestAgent(t *testing.T, llm LLM) (*Agent, *store.Store) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	a := New(llm, kino.New(), st, loc, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.now = func() time.Time { return time.Date(2026, 11, 3, 21, 0, 0, 0, loc) }
	return a, st
}

func TestToolLoopRemembersAndSchedules(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "text", Text: "щас"},
			{Type: "tool_use", ID: "t1", Name: "remember", Input: json.RawMessage(`{"fact":"зовут Рауан"}`)},
			{Type: "tool_use", ID: "t2", Name: "set_reminder", Input: json.RawMessage(`{"at":"2026-11-04 07:00","text":"подъём, зал ждёт 💪"}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Запомнил, Рауан!\n---\nЗавтра в 7 напомню про зал"}}},
	}}
	a, st := newTestAgent(t, llm)

	replies, err := a.Handle(context.Background(), "+77713061616", "я Рауан, разбуди меня в зал в 7")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 2 || replies[1] != "Завтра в 7 напомню про зал" {
		t.Fatalf("replies: %q", replies)
	}

	// Second call must carry the tool results back to the model.
	second := llm.reqs[1].Messages
	last := second[len(second)-1]
	if last.Role != "user" || len(last.Content) != 2 || last.Content[0].Type != "tool_result" || last.Content[0].IsError {
		t.Fatalf("tool results not returned: %+v", last)
	}

	u := st.User("+77713061616", 1)
	if len(u.Facts) != 1 || u.Facts[0] != "зовут Рауан" || len(u.History) != 2 {
		t.Fatalf("user state: %+v", u)
	}
	rem := st.PendingReminders("+77713061616")
	if len(rem) != 1 || rem[0].At.UTC().Hour() != 2 { // 07:00 Almaty = 02:00 UTC
		t.Fatalf("reminder: %+v", rem)
	}

	// The memory now shows up in the system prompt.
	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}}}
	if _, err := a.Handle(context.Background(), "+77713061616", "ещё раз"); err != nil {
		t.Fatal(err)
	}
	sys := llm.reqs[2].System[0].Text
	if !strings.Contains(sys, "зовут Рауан") {
		t.Fatal("fact missing from system prompt")
	}
	if msgs := llm.reqs[2].Messages; len(msgs) != 3 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("history not replayed: %+v", msgs)
	}
}

func TestPastReminderIsToolError(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "tool_use", ID: "t1", Name: "set_reminder", Input: json.RawMessage(`{"at":"2026-11-03 08:00","text":"x"}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "это время уже прошло"}}},
	}}
	a, _ := newTestAgent(t, llm)
	if _, err := a.Handle(context.Background(), "u", "напомни"); err != nil {
		t.Fatal(err)
	}
	res := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]
	if !res.IsError || !strings.Contains(res.Content, "past") {
		t.Fatalf("expected error result, got %+v", res)
	}
}

func TestSplitBubbles(t *testing.T) {
	got := SplitBubbles("раз\n---\nдва\n---\n")
	if len(got) != 2 || got[0] != "раз" || got[1] != "два" {
		t.Fatalf("%q", got)
	}
	if got := SplitBubbles("одно"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

func TestHistoryAlternates(t *testing.T) {
	h := []store.Turn{{Role: "assistant", Text: "напоминание"}, {Role: "user", Text: "a"}, {Role: "user", Text: "b"}, {Role: "assistant", Text: "c"}, {Role: "assistant", Text: "⏰"}, {Role: "user", Text: "dangling"}}
	m := historyMessages(h)
	if len(m) != 2 || m[0].Content[0].Text != "a\nb" || m[1].Content[0].Text != "c\n⏰" {
		t.Fatalf("%+v", m)
	}
}
