package agent

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

type catchupLLM struct{ requests []claude.Request }

func (l *catchupLLM) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	l.requests = append(l.requests, req)
	text := "частичная заметка"
	if len(req.System) > 0 && contains(req.System[0].Text, "3–6 short bullet points") {
		text = "- Договорились сдать деньги\n- Открыт вопрос по поездке\nДаты и дедлайны: сдать 5 000 ₸ до пятницы — Айгуль"
	}
	if len(req.System) > 0 && contains(req.System[0].Text, "personal note for one group member") {
		text = "Тебя попросили подтвердить участие до пятницы."
	}
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: text}}}, nil
}

type catchupGroupActions struct{ direct []string }

func (*catchupGroupActions) CreatePoll(context.Context, group.Message, string, []string, bool) (group.Poll, error) {
	return group.Poll{}, nil
}
func (*catchupGroupActions) ClosePoll(context.Context, group.Message, string) (group.Result, error) {
	return group.Result{}, nil
}
func (*catchupGroupActions) LinkBrowser(group.Message, string) {}
func (a *catchupGroupActions) DirectMessage(_ context.Context, _ group.Message, _ group.Author, text string) error {
	a.direct = append(a.direct, text)
	return nil
}

func TestGroupCatchupMapReduceAndPrivateDelivery(t *testing.T) {
	dir := t.TempDir()
	history, err := grouphistory.Open(dir, []byte("01234567890123456789012345678901"), 48)
	if err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, loc)
	history.SetNow(func() time.Time { return now })
	if _, err := history.Enable("tgg:parents"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2_000; i++ {
		author := "tg:2"
		name := "Айгуль"
		if i%200 == 0 {
			author, name = "tg:1", "Аня"
		}
		if _, err := history.Append("tgg:parents", grouphistory.Entry{At: now.Add(-time.Duration(2_000-i) * time.Minute), AuthorID: author, AuthorName: name, Text: "обсуждаем поездку"}); err != nil {
			t.Fatal(err)
		}
	}
	llm := &catchupLLM{}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	a.now = func() time.Time { return now }
	a.SetGroupHistory(history)
	actions := &catchupGroupActions{}
	a.SetGroupActions(actions)

	result, err := runGroupCatchup(context.Background(), a, toolCtx{now: now, group: &group.Message{GroupID: "tgg:parents", Author: group.Author{ID: "tg:1", Name: "Аня"}}, author: group.Author{ID: "tg:1", Name: "Аня"}}, []byte(`{"since":"48h"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := result.(map[string]string)
	if got["status"] != "ok" || !contains(got["summary"], "5 000") {
		t.Fatalf("result = %#v", got)
	}
	// 20 map chunks + one reduce + one personal note proves the history was
	// not pushed through one oversized model request.
	if len(llm.requests) != 22 {
		t.Fatalf("model calls = %d, want 22", len(llm.requests))
	}
	if len(actions.direct) != 1 || !contains(actions.direct[0], "подтвердить") {
		t.Fatalf("direct = %#v", actions.direct)
	}
}

func TestGroupCatchupSaysWhenHistoryWasNeverEnabled(t *testing.T) {
	a, _ := newTestAgent(t, &catchupLLM{})
	result, err := runGroupCatchup(context.Background(), a, toolCtx{now: a.now(), group: &group.Message{GroupID: "tgg:parents", Author: group.Author{ID: "tg:1"}}}, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got := result.(map[string]string)
	if got["status"] != "not_recording" || !contains(got["message"], "не запоминал") {
		t.Fatalf("result = %#v", got)
	}
}

func contains(s, part string) bool {
	return len(part) == 0 || (len(s) >= len(part) && stringContains(s, part))
}

func stringContains(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
