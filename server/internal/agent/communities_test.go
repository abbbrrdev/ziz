package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/group"
)

type fakeCommunityActions struct {
	created    communities.Community
	createErr  error
	lastOwner  string
	lastMsg    *group.Message
	lastTopic  string
	lastCity   string
	lastPublic bool
	createN    int

	found []communities.Community
	findN int

	byGroup   communities.Community
	byGroupOK bool

	reportErr    error
	lastReportID string
	lastReason   string
	reportN      int
}

func (f *fakeCommunityActions) Create(_ context.Context, owner string, msg *group.Message, topic, city, title, description, rules string, public bool) (communities.Community, error) {
	f.createN++
	f.lastOwner, f.lastMsg, f.lastTopic, f.lastCity, f.lastPublic = owner, msg, topic, city, public
	return f.created, f.createErr
}
func (f *fakeCommunityActions) Find(_ context.Context, topic, city string) []communities.Community {
	f.findN++
	f.lastTopic, f.lastCity = topic, city
	return f.found
}
func (f *fakeCommunityActions) ByGroup(_ context.Context, groupID string) (communities.Community, bool) {
	return f.byGroup, f.byGroupOK
}
func (f *fakeCommunityActions) Report(_ context.Context, owner, communityID, reason string) error {
	f.reportN++
	f.lastOwner, f.lastReportID, f.lastReason = owner, communityID, reason
	return f.reportErr
}

func TestCommunityToolsWithoutActionsError(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCommunityActions(nil, []string{"футбол"})
	cases := []struct{ name, input string }{
		{"community_create", `{"topic":"футбол","city":"Астана","title":"x","age_18_confirmed":true}`},
		{"community_find", `{"age_18_confirmed":true}`},
		{"community_report", `{"reason":"спам"}`},
	}
	for _, c := range cases {
		if _, err := a.toolIndex[c.name].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(c.input)); !errors.Is(err, errNoCommunities) {
			t.Fatalf("%s: err = %v, want errNoCommunities", c.name, err)
		}
	}
}

func TestCommunityCreateRequiresGroup(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{}
	a.SetCommunityActions(fake, []string{"футбол"})
	_, err := a.toolIndex["community_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"topic":"футбол","city":"Астана","title":"x","age_18_confirmed":true}`))
	if err == nil {
		t.Fatal("want an error when tc.group is nil")
	}
	if fake.createN != 0 {
		t.Fatal("Create must not be called without a group")
	}
}

func TestCommunityCreateRequiresAge18(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{}
	a.SetCommunityActions(fake, []string{"футбол"})
	tc := toolCtx{handle: "tg:1", group: &group.Message{GroupID: "tgg:1"}}
	_, err := a.toolIndex["community_create"].run(context.Background(), a, tc, json.RawMessage(`{"topic":"футбол","city":"Астана","title":"x","age_18_confirmed":false}`))
	if !errors.Is(err, errNo18) {
		t.Fatalf("err = %v, want errNo18", err)
	}
	if fake.createN != 0 {
		t.Fatal("Create must not be called without age_18_confirmed")
	}
}

func TestCommunityCreatePassesGroupAndOwnerAndReportsNoteWhenNoLink(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{created: communities.Community{ID: "c1", Topic: "футбол", City: "Астана", Title: "Футбол Астана"}}
	a.SetCommunityActions(fake, []string{"футбол"})
	tc := toolCtx{handle: "tg:1", group: &group.Message{GroupID: "tgg:1"}}
	out, err := a.toolIndex["community_create"].run(context.Background(), a, tc, json.RawMessage(`{"topic":"футбол","city":"Астана","title":"Футбол Астана","public":true,"age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastOwner != "tg:1" || fake.lastMsg == nil || fake.lastMsg.GroupID != "tgg:1" || !fake.lastPublic {
		t.Fatalf("unexpected call: owner=%s msg=%+v public=%v", fake.lastOwner, fake.lastMsg, fake.lastPublic)
	}
	m, ok := out.(map[string]any)
	if !ok || m["note"] == nil || m["invite_link"] != nil {
		t.Fatalf("expected a note about missing invite link, got %+v", out)
	}
}

func TestCommunityCreateReturnsInviteLinkWhenPresent(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{created: communities.Community{ID: "c1", InviteLink: "https://t.me/+abc"}}
	a.SetCommunityActions(fake, []string{"футбол"})
	tc := toolCtx{handle: "tg:1", group: &group.Message{GroupID: "tgg:1"}}
	out, err := a.toolIndex["community_create"].run(context.Background(), a, tc, json.RawMessage(`{"topic":"футбол","city":"Астана","title":"x","age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["invite_link"] != "https://t.me/+abc" || m["note"] != nil {
		t.Fatalf("unexpected result: %+v", m)
	}
}

func TestCommunityFindRequiresAge18(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{}
	a.SetCommunityActions(fake, []string{"футбол"})
	if _, err := a.toolIndex["community_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"age_18_confirmed":false}`)); !errors.Is(err, errNo18) {
		t.Fatalf("err = %v, want errNo18", err)
	}
	if fake.findN != 0 {
		t.Fatal("Find must not be called without age_18_confirmed")
	}
}

func TestCommunityFindNoResults(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{found: nil}
	a.SetCommunityActions(fake, []string{"футбол"})
	rich := &fakeRichActions{}
	a.SetRichActions(rich)
	out, err := a.toolIndex["community_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"topic":"футбол","city":"Астана","age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if list, ok := m["communities"].([]any); !ok || len(list) != 0 {
		t.Fatalf("want an empty list, got %+v", m)
	}
	if rich.n != 0 {
		t.Fatal("no card should be shown for zero results")
	}
}

func TestCommunityFindSingleResultSpeaksLinkAsTextNoCard(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{found: []communities.Community{{ID: "c1", Title: "Футбол Астана", InviteLink: "https://t.me/+abc"}}}
	a.SetCommunityActions(fake, []string{"футбол"})
	rich := &fakeRichActions{}
	a.SetRichActions(rich)
	out, err := a.toolIndex["community_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if rich.n != 0 {
		t.Fatal("a single result must not go through show_options (needs 2+ items)")
	}
	m := out.(map[string]any)
	list := m["communities"].([]any)
	if len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	item := list[0].(map[string]any)
	if item["invite_link"] != "https://t.me/+abc" {
		t.Fatalf("single result must carry its link as plain data: %+v", item)
	}
}

func TestCommunityFindFallsBackToPlainLinksWithoutRichActions(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{found: []communities.Community{
		{ID: "c1", Title: "A", InviteLink: "https://t.me/+a"},
		{ID: "c2", Title: "B", InviteLink: "https://t.me/+b"},
	}}
	a.SetCommunityActions(fake, []string{"футбол"})
	// a.rich is deliberately left nil (SetRichActions never called) — this
	// must not panic, it must fall back to plain data exactly like
	// internal/agent/sites.go's site_preview_styles does.
	out, err := a.toolIndex["community_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	list := out.(map[string]any)["communities"].([]any)
	if len(list) != 2 {
		t.Fatalf("list = %+v", list)
	}
	for _, item := range list {
		if item.(map[string]any)["invite_link"] == nil {
			t.Fatalf("without a.rich, every result must carry its link as plain data: %+v", item)
		}
	}
}

func TestCommunityFindMultipleResultsShowCardAndOmitLinkFromJSON(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{found: []communities.Community{
		{ID: "c1", Title: "A", InviteLink: "https://t.me/+a"},
		{ID: "c2", Title: "B", InviteLink: "https://t.me/+b"},
		{ID: "c3", Title: "C", InviteLink: ""}, // no link yet — must be excluded entirely
	}}
	a.SetCommunityActions(fake, []string{"футбол"})
	rich := &fakeRichActions{}
	a.SetRichActions(rich)
	out, err := a.toolIndex["community_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"age_18_confirmed":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if rich.n != 1 {
		t.Fatalf("want exactly one card shown, got n=%d", rich.n)
	}
	if len(rich.last.Items) != 2 {
		t.Fatalf("card must only include the two entries with an invite link: %+v", rich.last.Items)
	}
	m := out.(map[string]any)
	for _, item := range m["communities"].([]any) {
		if item.(map[string]any)["invite_link"] != nil {
			t.Fatalf("invite_link must not be retyped into JSON once a card was shown: %+v", item)
		}
	}
}

func TestCommunityReportRequiresReason(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{}
	a.SetCommunityActions(fake, []string{"футбол"})
	if _, err := a.toolIndex["community_report"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"community_id":"c1"}`)); err == nil {
		t.Fatal("want an error without a reason")
	}
	if fake.reportN != 0 {
		t.Fatal("Report must not be called without a reason")
	}
}

func TestCommunityReportResolvesByGroupWhenIDOmitted(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{byGroup: communities.Community{ID: "c1"}, byGroupOK: true}
	a.SetCommunityActions(fake, []string{"футбол"})
	tc := toolCtx{handle: "tg:1", group: &group.Message{GroupID: "tgg:1"}}
	if _, err := a.toolIndex["community_report"].run(context.Background(), a, tc, json.RawMessage(`{"reason":"спам"}`)); err != nil {
		t.Fatal(err)
	}
	if fake.lastReportID != "c1" || fake.lastReason != "спам" {
		t.Fatalf("unexpected report: id=%s reason=%s", fake.lastReportID, fake.lastReason)
	}
}

func TestCommunityReportRequiresIDOutsideItsOwnGroup(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeCommunityActions{}
	a.SetCommunityActions(fake, []string{"футбол"})
	if _, err := a.toolIndex["community_report"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"reason":"спам"}`)); err == nil {
		t.Fatal("want an error: no group and no explicit community_id")
	}
	if fake.reportN != 0 {
		t.Fatal("Report must not be called")
	}
}

func TestCommunityGroupToolAllowList(t *testing.T) {
	if !groupToolAllowed("community_create") || !groupToolAllowed("community_report") {
		t.Fatal("community_create/community_report must be allowed in groups")
	}
	if groupToolAllowed("community_find") {
		t.Fatal("community_find must not be offered inside a group chat")
	}
}
