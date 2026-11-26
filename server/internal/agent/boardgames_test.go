package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/group"
)

type fakeBoardgameActions struct {
	created        BoardgameCreated
	createErr      error
	lastOwner      string
	lastNotes      string
	lastOptions    []boardgames.Option
	lastWantLink   bool
	summary        boardgames.Summary
	summaryErr     error
	lastSummaryID  string
	chosen         boardgames.Meetup
	chosenErr      error
	lastChooseID   string
	lastChooseWhat string
}

func (f *fakeBoardgameActions) Create(_ context.Context, owner string, _ *group.Message, notes string, options []boardgames.Option, wantLink bool) (BoardgameCreated, error) {
	f.lastOwner, f.lastNotes, f.lastOptions, f.lastWantLink = owner, notes, options, wantLink
	return f.created, f.createErr
}

func (f *fakeBoardgameActions) Summary(_ context.Context, owner, meetupID string) (boardgames.Summary, error) {
	f.lastOwner, f.lastSummaryID = owner, meetupID
	return f.summary, f.summaryErr
}

func (f *fakeBoardgameActions) Choose(_ context.Context, owner string, _ *group.Message, meetupID, option string) (boardgames.Meetup, error) {
	f.lastOwner, f.lastChooseID, f.lastChooseWhat = owner, meetupID, option
	return f.chosen, f.chosenErr
}

func TestBoardgameToolsWithoutActionsError(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetBoardgameActions(nil) // registers the tool defs with no implementation behind them
	for _, name := range []string{"boardgame_meetup_create", "boardgame_meetup_summary", "boardgame_meetup_choose"} {
		if _, err := a.toolIndex[name].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"options":[{"label":"Пятница","date_iso":"2026-11-27"}],"option":"x"}`)); !errors.Is(err, errNoBoardgames) {
			t.Fatalf("%s: err = %v, want errNoBoardgames", name, err)
		}
	}
}

func TestBoardgameMeetupCreatePassesOptionsThroughAndReturnsURL(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeBoardgameActions{created: BoardgameCreated{
		Meetup: boardgames.Meetup{ID: "m1", Options: []boardgames.Option{{ID: "fri", Label: "Пятница"}}},
		URL:    "https://ziz.example.kz/i/abc",
	}}
	a.SetBoardgameActions(fake)
	in := json.RawMessage(`{"notes":"без алкоголя","want_link":true,"options":[{"label":"Пятница","date_iso":"2026-11-27","time":"19:00"}]}`)
	out, err := a.toolIndex["boardgame_meetup_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastOwner != "tg:1" || fake.lastNotes != "без алкоголя" || !fake.lastWantLink {
		t.Fatalf("fields not passed through: owner=%q notes=%q wantLink=%v", fake.lastOwner, fake.lastNotes, fake.lastWantLink)
	}
	if len(fake.lastOptions) != 1 || fake.lastOptions[0].Label != "Пятница" || fake.lastOptions[0].DateISO != "2026-11-27" {
		t.Fatalf("options not passed through: %#v", fake.lastOptions)
	}
	m, ok := out.(map[string]any)
	if !ok || m["url"] != "https://ziz.example.kz/i/abc" || m["meetup_id"] != "m1" {
		t.Fatalf("result = %#v", out)
	}
}

func TestBoardgameMeetupSummaryDefaultsMeetupID(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeBoardgameActions{summary: boardgames.Summary{Respondents: 3}}
	a.SetBoardgameActions(fake)
	out, err := a.toolIndex["boardgame_meetup_summary"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastSummaryID != "" {
		t.Fatalf("lastSummaryID = %q, want empty (defaults to the active meetup server-side)", fake.lastSummaryID)
	}
	m, ok := out.(map[string]any)
	if !ok || m["respondents"] != 3 {
		t.Fatalf("result = %#v", out)
	}
}

func TestBoardgameMeetupChooseRequiresOption(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetBoardgameActions(&fakeBoardgameActions{})
	if _, err := a.toolIndex["boardgame_meetup_choose"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected an error when option is empty")
	}
}

func TestBoardgameMeetupChoosePassesThrough(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeBoardgameActions{chosen: boardgames.Meetup{ID: "m1", ChosenID: "fri", Options: []boardgames.Option{{ID: "fri", Label: "Пятница", DateISO: "2026-11-27"}}}}
	a.SetBoardgameActions(fake)
	out, err := a.toolIndex["boardgame_meetup_choose"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"meetup_id":"m1","option":"Пятница"}`))
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastChooseID != "m1" || fake.lastChooseWhat != "Пятница" {
		t.Fatalf("args not passed through: id=%q option=%q", fake.lastChooseID, fake.lastChooseWhat)
	}
	m, ok := out.(map[string]any)
	if !ok || m["chosen"] != "Пятница" {
		t.Fatalf("result = %#v", out)
	}
}
