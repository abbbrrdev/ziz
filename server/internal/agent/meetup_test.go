package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

type fakeMeetupActions struct {
	creates int
	msg     group.Message
	req     MeetupCreateRequest
}

func (f *fakeMeetupActions) Create(_ context.Context, m group.Message, r MeetupCreateRequest) (MeetupResult, error) {
	f.creates++
	f.msg = m
	f.req = r
	return MeetupResult{ID: "id", Status: "poll"}, nil
}
func (*fakeMeetupActions) Cancel(context.Context, group.Message, string) (MeetupResult, error) {
	return MeetupResult{}, nil
}
func (*fakeMeetupActions) Reschedule(context.Context, group.Message, string, []string) (MeetupResult, error) {
	return MeetupResult{}, nil
}
func (*fakeMeetupActions) FindPlaces(context.Context, group.Message, string) ([]MeetupPlace, error) {
	return nil, nil
}
func (*fakeMeetupActions) ChoosePlace(context.Context, group.Message, string, string) (MeetupResult, error) {
	return MeetupResult{}, nil
}
func (*fakeMeetupActions) ProposeBooking(context.Context, group.Message, string, MeetupBookingRequest) error {
	return nil
}

func TestMeetupCreateValidatesAndUsesGroupAuthor(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeMeetupActions{}
	a.SetMeetupActions(f)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	msg := group.Message{GroupID: "tgg:1", Author: group.Author{ID: "tg:42"}, Text: "собери футбол"}
	tc := toolCtx{handle: "tgg:1", group: &msg, now: now, userText: msg.Text}
	valid := json.RawMessage(`{"activity":"футбол","district":"центр","budget":0,"slots":["2026-12-02T19:00:00+05:00","2026-12-03T19:00:00+05:00"]}`)
	if _, err := runMeetupCreate(context.Background(), a, tc, valid); err != nil {
		t.Fatal(err)
	}
	if f.creates != 1 || f.msg.Author.ID != "tg:42" || f.msg.GroupID != "tgg:1" || f.req.Budget == nil || *f.req.Budget != 0 {
		t.Fatalf("untrusted group/author or budget: %+v", f)
	}
	for _, raw := range []string{`{"activity":"футбол","district":"центр","slots":[]}`, `{"activity":"футбол","district":"центр","budget":1,"slots":[],"owner":"tg:evil"}`} {
		if _, err := runMeetupCreate(context.Background(), a, tc, json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	tc.group = nil
	if _, err := runMeetupCreate(context.Background(), a, tc, valid); err == nil {
		t.Fatal("private create accepted")
	}
	if f.creates != 1 {
		t.Fatal("invalid request created")
	}
}

func TestMeetupRejectsDatingAndCollection(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeMeetupActions{}
	a.SetMeetupActions(f)
	msg := group.Message{GroupID: "tgg:1", Author: group.Author{ID: "tg:42"}}
	tc := toolCtx{handle: msg.GroupID, group: &msg, now: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	valid := json.RawMessage(`{"activity":"футбол","district":"центр","budget":100,"slots":["2026-12-02T19:00:00+05:00","2026-12-03T19:00:00+05:00"]}`)
	for _, text := range []string{"найди девушку", "собери деньги"} {
		tc.userText = text
		if _, err := runMeetupCreate(context.Background(), a, tc, valid); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
	if f.creates != 0 {
		t.Fatal("created forbidden meetup")
	}
}

func TestMeetupSkillUsesAuthorAndHidesTools(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ok"}}}}}
	a, _ := newTestAgent(t, llm)
	a.SetMeetupActions(&fakeMeetupActions{})
	var checked string
	a.SetSkillGate(func(handle, module string) bool {
		if module == "meetup" {
			checked = handle
			return handle != "tg:42"
		}
		return true
	})
	_, err := a.HandleGroup(context.Background(), group.Message{GroupID: "tgg:1", Author: group.Author{ID: "tg:42", Name: "A"}, Text: "собери футбол"})
	if err != nil {
		t.Fatal(err)
	}
	if checked != "tg:42" {
		t.Fatalf("checked %q", checked)
	}
	for _, tool := range llm.reqs[0].Tools {
		if tool.Name == "meetup_create" {
			t.Fatal("disabled skill tool offered")
		}
	}
}

func TestMeetupToolOffByDefault(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	if _, ok := a.toolIndex["meetup_create"]; ok {
		t.Fatal("disabled tool registered")
	}
}

func TestMeetupSkillEnabledForGroupAuthor(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ok"}}}}}
	a, _ := newTestAgent(t, llm)
	a.SetMeetupActions(&fakeMeetupActions{})
	a.SetSkillGate(func(handle, module string) bool { return module != "meetup" || handle == "tg:42" })
	if _, err := a.HandleGroup(context.Background(), group.Message{GroupID: "tgg:1", Author: group.Author{ID: "tg:42", Name: "A"}, Text: "собери футбол"}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range llm.reqs[0].Tools {
		if tool.Name == "meetup_create" {
			found = true
		}
	}
	if !found {
		t.Fatal("author's enabled meetup tool missing")
	}
	if !strings.Contains(sysText(llm.reqs[0].System), "the person who requested it is the organizer") {
		t.Fatal("meetup prompt missing")
	}
}
