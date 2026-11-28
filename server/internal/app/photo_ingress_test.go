package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/helpers"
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
	store, err := sites.Open(dir, testKey)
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

// задача 30: every personal photo is cached for 24h so a later pptx "image"
// slide can reference it, regardless of caption or any other feature.
func TestIncomingPhotoIsRememberedForDocPhotos(t *testing.T) {
	receiver := &recordingPhotoReceiver{}
	store, err := docstore.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{}, photos: receiver, docStore: store}
	a.incomingPhoto(&dispatcher{ctx: context.Background()}, router{}, "tg:1", photoFixture(t), "image/png", "обед")
	pending, err := store.ListPendingPhotos("tg:1")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending photos = %+v, err=%v", pending, err)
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

// Live-test regression (точный репро): a photo of someone in a Tommy
// Hilfiger t-shirt plus "Где купить такую футболку" arriving as two separate
// messages (bare photo, then the pointer phrase) must still reach photo-shop
// — not the active meal tracker — once photo_pair.go joins them.
func TestIncomingPhotoWithActiveMealHelperAndShopPhraseReachesGenericPipeline(t *testing.T) {
	receiver := &recordingPhotoReceiver{}
	store, err := helpers.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Трекер питания", Icon: "🍽️", Goal: "есть осознанно"}, 5); err != nil {
		t.Fatal(err)
	}
	a := &app{
		cfg:        &config.Config{},
		photos:     receiver,
		photoPairs: newPhotoPairerWithAfter(time.Now, func(_ time.Duration, _ func()) func() bool { return func() bool { return true } }),
		helpers:    store,
		helperMeal: helpers.NewMealClassifier(&stubLLM{text: `{"is_food":true,"note":"еда"}`}), // must never be called
	}
	d := &dispatcher{ctx: context.Background()}
	text := "Где купить такую футболку"

	a.incomingPhoto(d, router{}, "tg:1", photoFixture(t), "image/png", "")
	if receiver.calls != 0 {
		t.Fatalf("bare photo must wait for the following text: calls=%d", receiver.calls)
	}
	a.incoming(d, router{}, "tg:1", text)
	if receiver.calls != 1 || len(receiver.captions) != 1 || receiver.captions[0] != text {
		t.Fatalf("shop-phrase caption must reach the generic pipeline, not the meal tracker: calls=%d captions=%q", receiver.calls, receiver.captions)
	}
	if h, ok := store.Get("tg:1", mealHelperID(t, store)); ok && len(h.Entries) != 0 {
		t.Fatalf("the meal tracker must not log anything for this request: %+v", h.Entries)
	}
}

func mealHelperID(t *testing.T, s *helpers.Store) string {
	t.Helper()
	list := s.List("tg:1")
	if len(list) != 1 {
		t.Fatalf("expected exactly one helper, got %+v", list)
	}
	return list[0].ID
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

func TestIncomingGreetingAfterPhotoIsNotLost(t *testing.T) {
	receiver := &recordingPhotoReceiver{handleText: true}
	a := &app{
		cfg: &config.Config{}, photos: receiver,
		photoPairs: newPhotoPairerWithAfter(time.Now, func(_ time.Duration, _ func()) func() bool { return func() bool { return true } }),
	}
	d := &dispatcher{ctx: context.Background()}
	a.incomingPhoto(d, router{}, "tg:1", photoFixture(t), "image/png", "")
	a.incoming(d, router{}, "tg:1", "Привет!")
	if receiver.calls != 1 || len(receiver.captions) != 1 || receiver.captions[0] != "" {
		t.Fatalf("photo was not delivered without the greeting: calls=%d captions=%q", receiver.calls, receiver.captions)
	}
	if len(receiver.personalTexts) != 1 || receiver.personalTexts[0] != "Привет!" {
		t.Fatalf("greeting did not continue as chat text: %q", receiver.personalTexts)
	}
}
