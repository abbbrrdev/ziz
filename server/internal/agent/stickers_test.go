package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/group"
)

type fakeStickerActions struct {
	owner, topic string
	count        int
	result       StickerResult
	err          error
}

func (f *fakeStickerActions) Create(_ context.Context, owner, topic string, count int) (StickerResult, error) {
	f.owner, f.topic, f.count = owner, topic, count
	return f.result, f.err
}

func TestCreateStickersForwardsTopicAndDefaultsCount(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeStickerActions{result: StickerResult{Count: 8, TelegramLink: "t.me/addstickers/cat_by_ziz_bot"}}
	a.SetStickerActions(fake)

	in := json.RawMessage(`{"topic":"кот в шапке-тымаке"}`)
	out, err := a.toolIndex["create_stickers"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.owner != "tg:1" || fake.topic != "кот в шапке-тымаке" || fake.count != 8 {
		t.Fatalf("Create called with %#v", fake)
	}
	result := out.(StickerResult)
	if result.Count != 8 || result.TelegramLink == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestCreateStickersForwardsExplicitCount(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeStickerActions{}
	a.SetStickerActions(fake)
	in := json.RawMessage(`{"topic":"кот","count":12}`)
	if _, err := a.toolIndex["create_stickers"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err != nil {
		t.Fatal(err)
	}
	if fake.count != 12 {
		t.Errorf("count = %d, want 12", fake.count)
	}
}

func TestCreateStickersRejectsEmptyTopic(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetStickerActions(&fakeStickerActions{})
	in := json.RawMessage(`{"topic":"   "}`)
	if _, err := a.toolIndex["create_stickers"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("expected an error for an empty topic")
	}
}

func TestCreateStickersRejectsGroups(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetStickerActions(&fakeStickerActions{})
	in := json.RawMessage(`{"topic":"кот"}`)
	tc := toolCtx{handle: "tgg:1", group: &group.Message{}}
	if _, err := a.toolIndex["create_stickers"].run(context.Background(), a, tc, in); err == nil {
		t.Fatal("expected an error in a group chat")
	}
}

func TestCreateStickersDisabledWithoutActions(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	if _, ok := a.toolIndex["create_stickers"]; ok {
		t.Fatal("create_stickers should not be registered before SetStickerActions")
	}
	_ = errNoStickers // sanity: the sentinel error type-checks and is reachable
}

func TestCreateStickersSurfacesActionsError(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetStickerActions(&fakeStickerActions{err: errors.New("лимит на сегодня закончился")})
	in := json.RawMessage(`{"topic":"кот"}`)
	if _, err := a.toolIndex["create_stickers"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("expected the underlying error to surface")
	}
}
