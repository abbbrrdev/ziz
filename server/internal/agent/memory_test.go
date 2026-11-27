package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/store"
)

var agentMemoryTestKey = []byte("01234567890123456789012345678901")

func newAgentMemory(t *testing.T) *memory.Store {
	t.Helper()
	m, err := memory.Open(t.TempDir(), agentMemoryTestKey, 365, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPersonalMemoryIndexesAndAddsAutomaticPastContext(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Хорошая идея."}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Ты хотел билеты в театр."}}},
	}}
	a, _ := newTestAgent(t, llm)
	m := newAgentMemory(t)
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	if _, err := a.Handle(context.Background(), "tg:1", "Маме на день рождения хочу подарить билеты в театр"); err != nil {
		t.Fatal(err)
	}
	waitForMemory(t, m, "tg:1", "билеты")
	if _, err := a.Handle(context.Background(), "tg:1", "Помнишь, что я говорил про подарок маме?"); err != nil {
		t.Fatal(err)
	}
	var prompt strings.Builder
	for _, block := range llm.reqs[1].System {
		prompt.WriteString(block.Text)
	}
	if !strings.Contains(prompt.String(), "билеты в театр") || !strings.Contains(prompt.String(), "2026-11-03") {
		t.Fatalf("past context missing: %s", prompt.String())
	}
	seen := false
	for _, tool := range llm.reqs[1].Tools {
		seen = seen || tool.Name == "memory_search"
	}
	if !seen {
		t.Fatal("personal memory_search tool was not registered")
	}
}

func waitForMemory(t *testing.T, m *memory.Store, handle, query string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if matches, _ := m.Search(context.Background(), handle, query, time.Time{}, 1); len(matches) > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("memory index did not appear for %s", handle)
}

func TestForgetThisAndForgetAllRemoveIndexedMemory(t *testing.T) {
	llm := &scriptedLLM{}
	a, st := newTestAgent(t, llm)
	m := newAgentMemory(t)
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	now := time.Now()
	if err := st.Remember("tg:1", "люблю пионы"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remember("tg:1", "люблю пионы", "Люблю пионы", now); err != nil {
		t.Fatal(err)
	}
	if err := m.Index(context.Background(), "tg:1", "telegram", memory.Record{Role: "user", Text: "Люблю пионы", At: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Handle(context.Background(), "tg:1", "забудь это"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Search(context.Background(), "tg:1", "пионы", time.Time{}, 5); len(got) != 0 || len(m.Facts("tg:1")) != 0 || len(st.User("tg:1", 0).Facts) != 0 {
		t.Fatalf("forget this left data: %#v %#v %#v", got, m.Facts("tg:1"), st.User("tg:1", 0))
	}
	if err := m.Index(context.Background(), "tg:1", "telegram", memory.Record{Role: "user", Text: "адрес ресторана", At: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendHistory("tg:1", storeTurn("secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Handle(context.Background(), "tg:1", "забудь всё"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Search(context.Background(), "tg:1", "ресторан", time.Time{}, 5); len(got) != 0 || len(st.User("tg:1", 0).History) != 0 {
		t.Fatalf("forget all left data: %#v %#v", got, st.User("tg:1", 0))
	}
}

func TestRememberUsesEncryptedMemoryWhenEnabled(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "m1", Name: "remember", Input: json.RawMessage(`{"fact":"не ем мясо"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Учту."}}},
	}}
	a, st := newTestAgent(t, llm)
	m := newAgentMemory(t)
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	if _, err := a.Handle(context.Background(), "tg:1", "Запомни: я не ем мясо"); err != nil {
		t.Fatal(err)
	}
	if legacy := st.User("tg:1", 0).Facts; len(legacy) != 0 {
		t.Fatalf("new memory fact leaked to plaintext state: %#v", legacy)
	}
	facts := m.Facts("tg:1")
	if len(facts) != 1 || facts[0].Text != "не ем мясо" || facts[0].Source != "Запомни: я не ем мясо" {
		t.Fatalf("encrypted fact = %#v", facts)
	}
}

func TestMemorySearchToolReturnsDatedMatches(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "m1", Name: "memory_search", Input: json.RawMessage(`{"query":"адрес ресторана"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Нашла."}}},
	}}
	a, _ := newTestAgent(t, llm)
	m := newAgentMemory(t)
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	if err := m.Index(context.Background(), "tg:1", "telegram", memory.Record{Role: "user", Text: "Адрес ресторана: Кунаева 10", At: a.now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Handle(context.Background(), "tg:1", "Найди сохранённый адрес ресторана"); err != nil {
		t.Fatal(err)
	}
	last := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]
	if !strings.Contains(last.Content, "2026-11-03") || !strings.Contains(last.Content, "Кунаева 10") {
		t.Fatalf("tool result = %#v", last)
	}
}

func storeTurn(text string) store.Turn { return store.Turn{Role: "user", Text: text, At: time.Now()} }

func TestGroupNeverIndexesOrExposesPersonalMemory(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Окей"}}}}}
	a, _ := newTestAgent(t, llm)
	m := newAgentMemory(t)
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	if _, err := a.HandleGroup(context.Background(), group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "подарок маме", AddressedToZiz: true}); err != nil {
		t.Fatal(err)
	}
	for _, tool := range llm.reqs[0].Tools {
		if tool.Name == "memory_search" {
			t.Fatal("memory_search leaked into group tools")
		}
	}
	if got, _ := m.Search(context.Background(), "tgg:1", "подарок", time.Time{}, 5); len(got) != 0 {
		t.Fatalf("group message was indexed: %#v", got)
	}
}
