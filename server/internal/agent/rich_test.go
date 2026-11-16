package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/rich"
)

type fakeRichActions struct {
	err    error
	last   rich.Options
	choice rich.Choices
	n      int
}

func (f *fakeRichActions) ShowOptions(_ context.Context, _ string, _ *group.Message, options rich.Options) error {
	f.n++
	f.last = options
	return f.err
}
func (f *fakeRichActions) AskChoice(_ context.Context, _ string, _ *group.Message, choices rich.Choices) error {
	f.n++
	f.choice = choices
	return f.err
}

func TestRunShowOptionsSuccess(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeRichActions{}
	a.SetRichActions(fake)

	in := json.RawMessage(`{"title":"Кино","items":[{"title":"Дюна"},{"title":"Аватар"}]}`)
	out, err := a.toolIndex["show_options"].run(context.Background(), a, toolCtx{handle: "u1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.n != 1 || fake.last.Title != "Кино" {
		t.Fatalf("fake.n=%d fake.last=%+v", fake.n, fake.last)
	}
	res, ok := out.(map[string]any)
	if !ok || res["shown"] != true {
		t.Fatalf("result = %#v, want shown:true", out)
	}
}

// TestRunShowOptionsAlreadyShown is the regression test for a model re-asking
// show_options every reply: when the card is a duplicate (rich.ErrAlreadyShown),
// the tool must return the specific "already shown" note as a normal
// (non-error) result, not surface it as a tool error.
func TestRunShowOptionsAlreadyShown(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeRichActions{err: rich.ErrAlreadyShown}
	a.SetRichActions(fake)

	in := json.RawMessage(`{"title":"Кино","items":[{"title":"Дюна"},{"title":"Аватар"}]}`)
	out, err := a.toolIndex["show_options"].run(context.Background(), a, toolCtx{handle: "u1"}, in)
	if err != nil {
		t.Fatalf("ErrAlreadyShown must not surface as a tool error, got %v", err)
	}
	res, ok := out.(map[string]any)
	note, _ := res["note"].(string)
	if !ok || res["shown"] != false || !strings.Contains(note, "не упоминай карточку/кнопки") {
		t.Fatalf("result = %#v", out)
	}
}

func TestRunShowOptionsOtherErrorStillSurfaces(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeRichActions{err: context.DeadlineExceeded}
	a.SetRichActions(fake)

	in := json.RawMessage(`{"title":"Кино","items":[{"title":"Дюна"},{"title":"Аватар"}]}`)
	if _, err := a.toolIndex["show_options"].run(context.Background(), a, toolCtx{handle: "u1"}, in); err == nil {
		t.Fatal("a real error must still surface")
	}
}

func TestRunAskChoiceKeepsCallbackDataServerSide(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeRichActions{}
	a.SetRichActions(fake)

	out, err := a.toolIndex["ask_choice"].run(context.Background(), a, toolCtx{handle: "u1"}, json.RawMessage(`{"title":"Когда?","buttons":[{"label":"Сегодня","value":"сегодня"},{"label":"Завтра","value":"завтра"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if fake.n != 1 || fake.choice.Buttons[1].Value != "завтра" {
		t.Fatalf("choice = %#v", fake.choice)
	}
	if result := out.(map[string]any); result["shown"] != true {
		t.Fatalf("result = %#v", result)
	}
}
