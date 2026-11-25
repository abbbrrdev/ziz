package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/people"
)

func newTestPeople(t *testing.T, a *Agent) *people.Store {
	t.Helper()
	p, err := people.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetPeople(p)
	return p
}

func TestParseBirthdayRussianAndNumeric(t *testing.T) {
	for _, tc := range []struct {
		in       string
		birthday string
	}{
		{"14 марта", "03-14"},
		{"14.03", "03-14"},
		{"03-14", "03-14"},
		{"14 марта 1994", "03-14"},
	} {
		got, _, err := parseBirthday(tc.in)
		if err != nil || got != tc.birthday {
			t.Fatalf("parseBirthday(%q) = %q, %v; want %q", tc.in, got, err, tc.birthday)
		}
	}
}

func TestRememberBirthdayUsesStructuredMemory(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	p := newTestPeople(t, a)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "remember_birthday", Input: json.RawMessage(`{"name":"Дана","birthday":"14 марта","likes":["пионы","кофе"]}`)})
	if res.IsError || !strings.Contains(res.Content, `"birthday":"03-14"`) {
		t.Fatalf("result = %+v", res)
	}
	person, ok := p.Find("tg:1", "Дана")
	if !ok || len(person.Likes) != 2 {
		t.Fatalf("person = %+v, found=%v", person, ok)
	}
	if facts := st.User("tg:1", 0).Facts; len(facts) != 0 {
		t.Fatalf("birthday must not duplicate generic facts: %+v", facts)
	}
	if line := a.peopleLine("tg:1"); !strings.Contains(line, "Дана") || !strings.Contains(line, "14 марта") {
		t.Fatalf("people line = %q", line)
	}
}

func TestGroupCannotRememberAnotherPersonsBirthday(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	p := newTestPeople(t, a)
	tc := toolCtx{handle: "tgg:1", group: &group.Message{GroupID: "tgg:1"}, author: group.Author{ID: "tg:anna", Name: "Анна"}, now: a.now()}
	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "remember_birthday", Input: json.RawMessage(`{"name":"Дана","birthday":"14.03"}`)})
	if !res.IsError || !strings.Contains(res.Content, "message author") {
		t.Fatalf("foreign birthday must be rejected, got %+v", res)
	}
	if got := p.List("tg:anna"); len(got) != 0 {
		t.Fatalf("foreign birthday was persisted: %+v", got)
	}

	res = a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "remember_birthday", Input: json.RawMessage(`{"name":"Анна","birthday":"14.03"}`)})
	if res.IsError {
		t.Fatalf("author's own birthday must work: %+v", res)
	}
	if got := p.List("tg:anna"); len(got) != 1 || got[0].Source != "group_self" {
		t.Fatalf("own group birthday = %+v", got)
	}
}

func TestOrderFlowersRequiresSeparateConfirmationAndUsesTestOutreach(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	p := newTestPeople(t, a)
	if _, err := p.Upsert(people.Person{Owner: "tg:1", Name: "Дана", Birthday: "03-14", Likes: []string{"пионы"}, Source: "chat"}); err != nil {
		t.Fatal(err)
	}
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)

	tc := toolCtx{handle: "tg:1", now: a.now(), userText: "закажи Дане цветы"}
	search := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "search", Name: "order_flowers", Input: json.RawMessage(`{"person":"Дана","time":"10:00"}`)})
	if search.IsError || !strings.Contains(search.Content, "florists") || len(wa.to) != 0 {
		t.Fatalf("first flower step = %+v, sends=%v", search, wa.to)
	}

	selected := json.RawMessage(`{"person":"Дана","date":"2027-03-14","time":"10:00","budget":30000,"business":"Цветы","phone":"+77011112233"}`)
	wait := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "wait", Name: "order_flowers", Input: selected})
	if wait.IsError || !strings.Contains(wait.Content, "confirmation_required") || len(wa.to) != 0 {
		t.Fatalf("flower shop must wait for confirmation: %+v, sends=%v", wait, wa.to)
	}

	tc.userText = "да, отправляй"
	sent := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "send", Name: "order_flowers", Input: selected})
	if sent.IsError || !strings.Contains(sent.Content, `"sent":true`) {
		t.Fatalf("confirmed order = %+v", sent)
	}
	if len(wa.to) != 1 || wa.to[0] != "wa:+77713061616" || !strings.Contains(wa.text[0], "наличие") {
		t.Fatalf("test outreach = to:%v text:%v", wa.to, wa.text)
	}
}
