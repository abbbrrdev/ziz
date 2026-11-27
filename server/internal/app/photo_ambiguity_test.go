package app

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoedit"
)

// TestProductPhotoWithNoCaptionOffersAllApplicableButtons is задача 38 п.3:
// a captionless Product photo with the shop feature, an active meal
// helper, and photo-edit all available must offer all three, not guess.
func TestProductPhotoWithNoCaptionOffersAllApplicableButtons(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoShop, a.cfg.PhotoEdit = true, true
	helperStore, err := helpers.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := helperStore.Create(helpers.Helper{Owner: "wa:7701", Kind: helpers.Meal, Name: "Еда", Icon: "🍎", Goal: "следить за питанием", Instructions: "Записывай приёмы пищи."}, 3); err != nil {
		t.Fatal(err)
	}
	a.helpers = helperStore
	a.helperMeal = helpers.NewMealClassifier(&stubLLM{text: `{"is_food":true,"note":"еда"}`})
	editor := &fakeEditor{image: []byte{1, 2, 3}}
	ch := &fakeDocumentChannel{}
	a.photoEdit = &photoEditManager{a: a, r: router{plugins: []Channel{ch}}, store: mustOpenPhotoEditStore(t), editor: editor, model: "gpt-image-1-mini", perDay: 10}

	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .9, Extracted: photo.Extracted{Product: photo.ProductDescription{Type: "термос"}}}}
	search := &fakePhotoShopper{}
	m := newPhotoManager(a, r, nil, rich, classifier, search)
	image := photoFixture(t)
	m.Incoming(context.Background(), "wa:7701", image, "image/png", "")

	if len(wa.sent) == 0 {
		t.Fatal("no options were shown")
	}
	shown := wa.sent[len(wa.sent)-1]
	for _, want := range []string{"Найти где купить", "Посчитать калории", "Отредактировать"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("shown = %q, want it to offer %q", shown, want)
		}
	}
}

func TestProductPhotoWithNoFeaturesConfiguredFallsBackToSummary(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .9, Extracted: photo.Extracted{Product: photo.ProductDescription{Type: "термос"}}}}
	m := newPhotoManager(a, r, nil, rich, classifier)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "")
	if len(wa.sent) != 1 || strings.Contains(wa.sent[0], "photo:") {
		t.Fatalf("sent=%v, want a plain summary with no buttons", wa.sent)
	}
}

// TestProductPhotoEditButtonRunsConcreteAction is задача 38 п.3 end to end:
// pick "Отредактировать", then a concrete action, using the original photo
// bytes kept only for this disambiguation.
func TestProductPhotoEditButtonRunsConcreteAction(t *testing.T) {
	a, r, rich, actions, actionDir, wa := newPhotoTestApp(t)
	_ = actionDir
	a.cfg.PhotoEdit = true
	ch := &fakeDocumentChannel{}
	editor := &fakeEditor{image: []byte{9, 9, 9}}
	a.photoEdit = &photoEditManager{a: a, r: router{plugins: []Channel{ch}}, store: mustOpenPhotoEditStore(t), editor: editor, model: "gpt-image-1-mini", perDay: 10}

	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .9, Extracted: photo.Extracted{Product: photo.ProductDescription{Type: "сумка"}}}}
	m := newPhotoManager(a, r, nil, rich, classifier)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "")

	act, err := actions.ResolveNumber("wa:7701", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act.Payload, "offer_edit") {
		t.Fatalf("first option = %q, want offer_edit", act.Payload)
	}
	if !m.HandlePersonal(context.Background(), "wa:7701", act.Payload) {
		t.Fatal("offer_edit was not routed")
	}
	if !strings.Contains(wa.sent[len(wa.sent)-1], "Убрать фон") {
		t.Fatalf("second round = %q, want the concrete edit actions", wa.sent[len(wa.sent)-1])
	}

	act2, err := actions.ResolveNumber("wa:7701", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act2.Payload, "edit_remove_bg") {
		t.Fatalf("second option = %q, want edit_remove_bg", act2.Payload)
	}
	if !m.HandlePersonal(context.Background(), "wa:7701", act2.Payload) {
		t.Fatal("edit_remove_bg was not routed")
	}
	if editor.calls != 1 || editor.gotReq.Action != photoedit.RemoveBackground {
		t.Fatalf("editor calls=%d action=%v", editor.calls, editor.gotReq.Action)
	}
	if len(ch.docsData) != 1 {
		t.Fatal("edited file was not delivered")
	}
}

// TestProductPhotoAddCaptionAsksForTextThenDraws covers the free-text
// follow-up step that "Добавить надпись" needs.
func TestProductPhotoAddCaptionAsksForTextThenDraws(t *testing.T) {
	a, r, rich, actions, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoEdit = true
	ch := &fakeDocumentChannel{}
	a.photoEdit = &photoEditManager{a: a, r: router{plugins: []Channel{ch}}, store: mustOpenPhotoEditStore(t), editor: nil, model: "gpt-image-1-mini", perDay: 10}

	classifier := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Product, Confidence: .9, Extracted: photo.Extracted{Product: photo.ProductDescription{Type: "кружка"}}}}
	m := newPhotoManager(a, r, nil, rich, classifier)
	m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", "")

	act, _ := actions.ResolveNumber("wa:7701", "", "", "1")
	m.HandlePersonal(context.Background(), "wa:7701", act.Payload) // offer_edit
	act2, _ := actions.ResolveNumber("wa:7701", "", "", "5")       // "Добавить надпись" is 5th
	if !strings.Contains(act2.Payload, "edit_add_caption") {
		t.Fatalf("option 5 = %q, want edit_add_caption", act2.Payload)
	}
	m.HandlePersonal(context.Background(), "wa:7701", act2.Payload)
	if !strings.Contains(wa.sent[len(wa.sent)-1], "текст") {
		t.Fatalf("sent=%v, want a question asking for the caption text", wa.sent)
	}

	if !m.HandlePersonal(context.Background(), "wa:7701", "Скидка 50%") {
		t.Fatal("free-text caption answer was not routed")
	}
	if len(ch.docsData) != 1 {
		t.Fatal("captioned file was not delivered")
	}
}

func mustOpenPhotoEditStore(t *testing.T) *photoedit.Store {
	t.Helper()
	s, err := photoedit.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
