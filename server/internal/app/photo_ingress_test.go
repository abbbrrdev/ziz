package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/sites"
)

type recordingPhotoReceiver struct{ calls int }

func (r *recordingPhotoReceiver) Incoming(context.Context, string, []byte, string, string) { r.calls++ }
func (*recordingPhotoReceiver) IncomingGroup(context.Context, group.Message)               {}
func (*recordingPhotoReceiver) HandlePersonal(context.Context, string, string) bool        { return false }
func (*recordingPhotoReceiver) HandleGroup(context.Context, group.Message) bool            { return false }

func TestIncomingUncaptionedPhotoIsSavedForSitesAndStillClassified(t *testing.T) {
	dir := t.TempDir()
	store, err := sites.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	receiver := &recordingPhotoReceiver{}
	a := &app{
		cfg:    &config.Config{}, // empty allow-list admits this test sender
		sites:  sites.NewService(store, nil, "https://ziz.example.kz"),
		photos: receiver,
	}
	a.incomingPhoto(&dispatcher{ctx: context.Background()}, router{}, "tg:1", photoFixture(t), "image/png", "")
	if receiver.calls != 1 {
		t.Fatalf("ordinary photo handling calls = %d, want 1", receiver.calls)
	}
	pending, err := filepath.Glob(filepath.Join(dir, "sites", "pending", "*", "photo_*.jpg"))
	if err != nil || len(pending) != 1 {
		t.Fatalf("uncaptioned photo was not saved as pending: %v (%v)", pending, err)
	}
}

func TestIncomingPhotoRejectsUnsupportedMIMEBeforeVision(t *testing.T) {
	wa := &fakeChannel{}
	a := &app{cfg: &config.Config{}}
	a.incomingPhoto(&dispatcher{ctx: context.Background()}, router{plugins: []Channel{wa}}, "wa:1", []byte("heic"), "image/heic", "")
	if len(wa.sent) != 1 || wa.sent[0] != "wa:1|Этот формат фото пока не поддерживаю. Пришли JPEG, PNG или GIF; фото с iPhone в HEIC iMessage преобразует сам." {
		t.Fatalf("unsupported-image reply = %#v", wa.sent)
	}
}
