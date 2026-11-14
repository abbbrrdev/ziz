package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/helpers"
)

type fakeHelperActions struct {
	created   []helpers.Helper
	list      []helpers.Helper
	paused    map[string]bool
	deleted   []string
	logged    []string
	createErr error
}

func (f *fakeHelperActions) CreateFromTemplate(_ context.Context, owner string, kind helpers.Kind) (helpers.Helper, string, error) {
	if f.createErr != nil {
		return helpers.Helper{}, "", f.createErr
	}
	h := helpers.Helper{ID: "hlp_1", Slug: "abc123", Owner: owner, Kind: kind, Name: "Трекер питания", Icon: "🍽️"}
	f.created = append(f.created, h)
	return h, "https://ziz.example.kz/h/abc123", nil
}

func (f *fakeHelperActions) CreateCustom(_ context.Context, owner, name, icon, goal, instructions string, checkinTimes []string, weekdays []int) (helpers.Helper, string, error) {
	if f.createErr != nil {
		return helpers.Helper{}, "", f.createErr
	}
	h := helpers.Helper{ID: "hlp_2", Slug: "def456", Owner: owner, Kind: helpers.Custom, Name: name, Icon: icon, Goal: goal}
	f.created = append(f.created, h)
	return h, "https://ziz.example.kz/h/def456", nil
}

func (f *fakeHelperActions) List(owner string) []helpers.Helper { return f.list }
func (f *fakeHelperActions) URL(slug string) string             { return "https://ziz.example.kz/h/" + slug }

func (f *fakeHelperActions) SetPaused(owner, id string, paused bool) error {
	if f.paused == nil {
		f.paused = map[string]bool{}
	}
	f.paused[id] = paused
	return nil
}

func (f *fakeHelperActions) Delete(owner, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeHelperActions) Log(owner, id, text string, done bool) (helpers.Entry, error) {
	f.logged = append(f.logged, text)
	return helpers.Entry{At: time.Now(), Text: text, Done: done}, nil
}

func TestHelperCreateFromTemplate(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fa := &fakeHelperActions{}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_create",
		Input: json.RawMessage(`{"template":"meal"}`)})
	if res.IsError {
		t.Fatalf("helper_create failed: %s", res.Content)
	}
	if len(fa.created) != 1 || fa.created[0].Kind != helpers.Meal {
		t.Fatalf("created = %+v", fa.created)
	}
}

func TestHelperCreateCustom(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fa := &fakeHelperActions{}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_create",
		Input: json.RawMessage(`{"name":"Чтение","icon":"📚","goal":"читать","instructions":"прочитал?","checkin_times":["21:00"]}`)})
	if res.IsError {
		t.Fatalf("helper_create failed: %s", res.Content)
	}
	if len(fa.created) != 1 || fa.created[0].Kind != helpers.Custom || fa.created[0].Name != "Чтение" {
		t.Fatalf("created = %+v", fa.created)
	}
}

func TestHelperCreateWithoutActionsErrors(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_create",
		Input: json.RawMessage(`{"template":"meal"}`)})
	if !res.IsError {
		t.Fatal("expected an error when helpers are disabled")
	}
}

func TestHelperListIncludesStreakAndURL(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	today := a.now()
	fa := &fakeHelperActions{list: []helpers.Helper{
		{ID: "hlp_1", Slug: "abc", Name: "Зал", Icon: "🏋️", Kind: helpers.Gym,
			Entries: []helpers.Entry{{At: today, Text: "сходил", Done: true}}},
	}}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_list", Input: json.RawMessage(`{}`)})
	if res.IsError {
		t.Fatalf("helper_list failed: %s", res.Content)
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(res.Content), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0]["streak"].(float64) != 1 || out[0]["url"] != "https://ziz.example.kz/h/abc" {
		t.Fatalf("list = %+v", out)
	}
}

func TestHelperPauseAndDelete(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fa := &fakeHelperActions{}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_pause",
		Input: json.RawMessage(`{"id":"hlp_1","paused":true}`)})
	if res.IsError || !fa.paused["hlp_1"] {
		t.Fatalf("pause failed: %+v, %v", res, fa.paused)
	}
	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_delete",
		Input: json.RawMessage(`{"id":"hlp_1"}`)})
	if res.IsError || len(fa.deleted) != 1 || fa.deleted[0] != "hlp_1" {
		t.Fatalf("delete failed: %+v, %v", res, fa.deleted)
	}
}

func TestHelperLogDetectsConcernAndDoesNotLog(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fa := &fakeHelperActions{}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_log",
		Input: json.RawMessage(`{"id":"hlp_1","text":"я сутки не ела"}`)})
	if res.IsError {
		t.Fatalf("helper_log should not error on a concern signal: %s", res.Content)
	}
	if len(fa.logged) != 0 {
		t.Fatalf("a concerning entry must not be logged: %v", fa.logged)
	}
	if !strings.Contains(res.Content, `"concern":true`) {
		t.Fatalf("expected a concern flag in the result: %s", res.Content)
	}
}

func TestHelperLogNormalEntry(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fa := &fakeHelperActions{}
	a.SetHelperActions(fa)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "helper_log",
		Input: json.RawMessage(`{"id":"hlp_1","text":"сходил в зал","done":true}`)})
	if res.IsError {
		t.Fatalf("helper_log failed: %s", res.Content)
	}
	if len(fa.logged) != 1 || fa.logged[0] != "сходил в зал" {
		t.Fatalf("logged = %v", fa.logged)
	}
}

