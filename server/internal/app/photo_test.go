package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/store"
)

type fakePhotoClassifier struct {
	result photo.Classification
	calls  int
}

func (f *fakePhotoClassifier) Classify(_ context.Context, _ photo.Input) (photo.Classification, error) {
	f.calls++
	return f.result, nil
}

type fakePhotoShopper struct {
	results []shopResult
	product photo.ProductDescription
	calls   int
	err     error
}

func (f *fakePhotoShopper) Search(_ context.Context, product photo.ProductDescription) ([]shopResult, error) {
	f.calls++
	f.product = product
	return f.results, f.err
}

func photoFixture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 12, 8))
	im.Set(1, 1, color.RGBA{R: 100, G: 120, B: 140, A: 255})
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newPhotoTestApp(t *testing.T) (*app, router, *richManager, *action.Store, string, *fakePollChannel) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	actionDir := t.TempDir()
	actions, err := action.Open(actionDir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{Location: loc}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: st, actions: actions}
	wa := &fakePollChannel{}
	r := router{plugins: []Channel{wa}}
	return a, r, newRichManager(a, r, nil), actions, actionDir, wa
}

func TestPhotoCardKeepsImageAndExtractedDataOutOfActions(t *testing.T) {
	a, r, rich, actions, actionDir, wa := newPhotoTestApp(t)
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Receipt, Confidence: .95, Extracted: photo.Extracted{
		Summary: "Секретный обед", Total: 3600, Currency: "KZT", Items: []photo.Item{{Name: "секретная пицца", Price: 3600}},
	}}}
	m := newPhotoManager(a, r, nil, rich, classifier)
	image := photoFixture(t)
	m.Incoming(context.Background(), "wa:7701", image, "image/png", "обед")
	if classifier.calls != 1 || len(wa.sent) != 1 || len(wa.polls) != 1 {
		t.Fatalf("calls=%d sent=%v polls=%v", classifier.calls, wa.sent, wa.polls)
	}
	data, err := os.ReadFile(filepath.Join(actionDir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range [][]byte{image, []byte("Секретный обед"), []byte("секретная пицца"), []byte("3600")} {
		if bytes.Contains(data, private) {
			t.Fatalf("actions.json contains private photo data: %q", private)
		}
	}

	act, err := actions.ResolveNumber("wa:7701", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !m.HandlePersonal(context.Background(), "wa:7701", act.Payload) {
		t.Fatal("photo action was not routed")
	}
	if got := wa.sent[len(wa.sent)-1]; !strings.Contains(got, "На сколько человек") {
		t.Fatalf("choice performed a split instead of asking: %q", got)
	}
}

func TestGroupDocumentPhotoIsRejectedWithoutAction(t *testing.T) {
	a, r, _, _, actionDir, _ := newPhotoTestApp(t)
	groupStore, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Groups, a.cfg.GroupMaxDay, a.groups = "live", 100, groupStore
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gm := newGroupManager(a, &dispatcher{ctx: ctx, a: a, wg: &sync.WaitGroup{}})
	ch := &fakeGroupChannel{}
	gm.AddChannel("telegram", ch)
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Document, Confidence: .9, Extracted: photo.Extracted{Summary: "договор"}}}
	m := newPhotoManager(a, router{groups: gm}, gm, newRichManager(a, r, gm), classifier)
	m.IncomingGroup(context.Background(), group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Аня"}, Image: photoFixture(t), ImageMIME: "image/png"})
	replies, _ := ch.snapshot()
	if classifier.calls != 1 || len(replies) != 1 || !strings.Contains(replies[0], "только чеки и афиши") {
		t.Fatalf("calls=%d replies=%v", classifier.calls, replies)
	}
	data, err := os.ReadFile(filepath.Join(actionDir, "actions.json"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "договор") {
		t.Fatalf("rejected group document entered actions: %s", data)
	}
}

func TestGroupReceiptPhotoCanBeSplitByItems(t *testing.T) {
	a, r, _, actions, _, _ := newPhotoTestApp(t)
	groupStore, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Groups, a.cfg.GroupMaxDay, a.groups = "live", 100, groupStore
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gm := newGroupManager(a, &dispatcher{ctx: ctx, a: a, wg: &sync.WaitGroup{}})
	ch := &fakeGroupChannel{}
	gm.AddChannel("whatsapp", ch)
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Receipt, Confidence: .9, Extracted: photo.Extracted{
		Total: 4500, Items: []photo.Item{{Name: "пицца", Price: 3000}, {Name: "чай", Price: 1500}},
	}}}
	m := newPhotoManager(a, router{groups: gm}, gm, newRichManager(a, r, gm), classifier)
	photoMsg := group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:2", Name: "Аня"}, Image: photoFixture(t), ImageMIME: "image/png"}
	m.IncomingGroup(context.Background(), photoMsg)
	act, err := actions.ResolveNumber("wag:1", "wag:1", "wa:2", "2")
	if err != nil {
		t.Fatal(err)
	}
	photoMsg.Text, photoMsg.Image = act.Payload, nil
	if !m.HandleGroup(context.Background(), photoMsg) {
		t.Fatal("receipt action was not routed")
	}
	if _, ok := groupStore.ActiveBill("wag:1"); !ok {
		t.Fatal("item split was not created after an explicit choice")
	}
	m.HandleGroup(context.Background(), group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:2", Name: "Аня"}, Text: "я 1"})
	m.HandleGroup(context.Background(), group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:3", Name: "Бек"}, Text: "я 2"})
	m.HandleGroup(context.Background(), group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:2", Name: "Аня"}, Text: "Ziz, итог"})
	if _, ok := groupStore.ActiveBill("wag:1"); ok {
		t.Fatal("bill must close after the explicit summary request")
	}
	replies, _ := ch.snapshot()
	if len(replies) < 5 || !strings.Contains(replies[len(replies)-1], "Итого 4500") {
		t.Fatalf("replies=%v", replies)
	}
}

func TestPosterPhoneIsRememberedOnlyAfterChoice(t *testing.T) {
	a, r, rich, _, _, _ := newPhotoTestApp(t)
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	result := photo.Classification{Kind: photo.Poster, Confidence: .9, Extracted: photo.Extracted{Title: "Концерт", StartsAt: "2026-12-01 19:00", Phone: "+7 701 123 45 67"}}
	id := m.remember("wa:7701", "", "", result)
	if len(a.store.User("wa:7701", 0).Facts) != 0 {
		t.Fatal("phone must not be saved before a choice")
	}
	if !m.HandlePersonal(context.Background(), "wa:7701", "photo:"+id+":poster_phone") {
		t.Fatal("poster phone action was not routed")
	}
	facts := a.store.User("wa:7701", 0).Facts
	if len(facts) != 1 || !strings.Contains(facts[0], "+7 701 123 45 67") {
		t.Fatalf("facts=%v", facts)
	}
}

func TestPhotoShopDescribesItemAndSendsEveryLinkSeparately(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoShop = true
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .96, Extracted: photo.Extracted{Product: photo.ProductDescription{
		Type: "кроссовки", Color: "белые", Material: "кожа", Features: []string{"толстая подошва"},
	}}}}
	search := &fakePhotoShopper{results: []shopResult{
		{Title: "Белые кроссовки Puma", Price: "39 990 ₸", URL: "https://kaspi.kz/shop/p/puma-1"},
		{Title: "Кожаные кроссовки", URL: "https://www.wildberries.kz/catalog/2"},
		{Title: "Похожие белые кроссовки", Price: "42 000 KZT", URL: "https://www.lamoda.kz/p/3"},
	}}
	m := newPhotoManager(a, r, nil, rich, classifier, search)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "что это и где купить?")

	if classifier.calls != 1 || search.calls != 1 {
		t.Fatalf("vision=%d search=%d", classifier.calls, search.calls)
	}
	if search.product.Brand != "" {
		t.Fatalf("brand was invented for search: %#v", search.product)
	}
	if len(wa.sent) != 7 {
		t.Fatalf("sent=%v", wa.sent)
	}
	if !strings.Contains(wa.sent[0], "белые кроссовки. Материал: кожа") || strings.Contains(wa.sent[0], "Nike") {
		t.Fatalf("description=%q", wa.sent[0])
	}
	for i, want := range []string{"https://kaspi.kz/shop/p/puma-1", "https://www.wildberries.kz/catalog/2", "https://www.lamoda.kz/p/3"} {
		link := wa.sent[2+i*2]
		if !strings.HasSuffix(link, "|"+want) || strings.Count(link, "http") != 1 {
			t.Fatalf("link %d is not a separate message: %q", i, link)
		}
		if strings.Contains(wa.sent[1+i*2], "http") {
			t.Fatalf("item %d contains a link: %q", i, wa.sent[1+i*2])
		}
	}
}

func TestPhotoShopSaysWhenSearchHasNoResults(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoShop = true
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .9, Extracted: photo.Extracted{Product: photo.ProductDescription{Type: "сумка", Color: "чёрная"}}}}
	search := &fakePhotoShopper{}
	m := newPhotoManager(a, r, nil, rich, classifier, search)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "где купить?")

	if search.calls != 1 || len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "Точного совпадения") {
		t.Fatalf("search=%d sent=%v", search.calls, wa.sent)
	}
}

func TestPhotoShopRefusesToIdentifyAPerson(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoShop = true
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Person, Confidence: .98}}
	search := &fakePhotoShopper{}
	m := newPhotoManager(a, r, nil, rich, classifier, search)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "что это?")

	if classifier.calls != 1 || search.calls != 0 || len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "не помогаю опознавать") {
		t.Fatalf("vision=%d search=%d sent=%v", classifier.calls, search.calls, wa.sent)
	}
}
