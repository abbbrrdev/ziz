package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/sites"
)

type recordingPhotoReceiver struct {
	calls         int
	captions      []string
	personalTexts []string
	handleText    bool
}

func (r *recordingPhotoReceiver) Incoming(_ context.Context, _ string, _ []byte, _ string, caption string) {
	r.calls++
	r.captions = append(r.captions, caption)
}
func (*recordingPhotoReceiver) IncomingGroup(context.Context, group.Message) {}
func (r *recordingPhotoReceiver) HandlePersonal(_ context.Context, _ string, text string) bool {
	r.personalTexts = append(r.personalTexts, text)
	return r.handleText
}
func (*recordingPhotoReceiver) HandleGroup(context.Context, group.Message) bool { return false }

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

func TestIncomingPairsReferenceTextWithFollowingPhoto(t *testing.T) {
	receiver := &recordingPhotoReceiver{}
	a := &app{
		cfg:        &config.Config{},
		photos:     receiver,
		photoPairs: newPhotoPairerWithAfter(time.Now, func(_ time.Duration, _ func()) func() bool { return func() bool { return true } }),
	}
	d := &dispatcher{ctx: context.Background()}
	text := "где купить такую футболку?"

	a.incoming(d, router{}, "tg:1", text)
	if len(receiver.personalTexts) != 0 || receiver.calls != 0 {
		t.Fatalf("reference text must wait for a photo: texts=%v photos=%d", receiver.personalTexts, receiver.calls)
	}
	a.incomingPhoto(d, router{}, "tg:1", photoFixture(t), "image/png", "")
	if receiver.calls != 1 || len(receiver.captions) != 1 || receiver.captions[0] != text {
		t.Fatalf("following photo was not paired with text: calls=%d captions=%q", receiver.calls, receiver.captions)
	}
}

func TestIncomingPairsPhotoWithFollowingText(t *testing.T) {
	receiver := &recordingPhotoReceiver{}
	a := &app{
		cfg:        &config.Config{},
		photos:     receiver,
		photoPairs: newPhotoPairerWithAfter(time.Now, func(_ time.Duration, _ func()) func() bool { return func() bool { return true } }),
	}
	d := &dispatcher{ctx: context.Background()}
	text := "где купить такую футболку?"

	a.incomingPhoto(d, router{}, "tg:1", photoFixture(t), "image/png", "")
	if receiver.calls != 0 {
		t.Fatalf("bare photo must wait for following text: calls=%d", receiver.calls)
	}
	a.incoming(d, router{}, "tg:1", text)
	if receiver.calls != 1 || len(receiver.captions) != 1 || receiver.captions[0] != text {
		t.Fatalf("following text was not paired with photo: calls=%d captions=%q", receiver.calls, receiver.captions)
	}
}

func TestIncomingSendsOrdinaryTextToPhotoHandlerImmediately(t *testing.T) {
	receiver := &recordingPhotoReceiver{handleText: true}
	a := &app{
		cfg:        &config.Config{},
		photos:     receiver,
		photoPairs: newPhotoPairerWithAfter(time.Now, func(_ time.Duration, _ func()) func() bool { return func() bool { return true } }),
	}

	a.incoming(&dispatcher{ctx: context.Background()}, router{}, "tg:1", "поставь напоминание на семь")
	if len(receiver.personalTexts) != 1 || receiver.personalTexts[0] != "поставь напоминание на семь" {
		t.Fatalf("ordinary text was delayed: %#v", receiver.personalTexts)
	}
}
