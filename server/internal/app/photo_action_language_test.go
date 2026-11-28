package app

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photoaction"
)

func TestForeignMenuUsesUserLanguageAndHidesDescription(t *testing.T) {
	a, r, rich, _, _, wa := newPhotoTestApp(t)
	a.cfg.PhotoActions = true
	const owner = "wa:7701"
	if err := a.store.SetLang(owner, "ru"); err != nil {
		t.Fatal(err)
	}
	model := &scriptedLLM{resps: []*claude.Response{
		{Content: []claude.Block{{Type: "text", Text: `{"kind":"foreign","confidence":0.95,"fields":{"description":"Restaurant menu listing tempura and fried dishes with prices.","translation":"お茶 — tea — 500 yen; 天ぷら — tempura — 900 yen","recommendations":["tea","tempura"]}}`}}},
		{Content: []claude.Block{{Type: "text", Text: "Напитки:\nЧай — горячий напиток — 500 иен.\nГорячие блюда:\nТемпура — овощи в кляре — 900 иен.\nПопробуйте чай и темпуру."}}},
	}}
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	m.actionClassifier = photoaction.New(model)
	m.Incoming(context.Background(), owner, photoFixture(t), "image/png", "")
	if len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "Напитки") || !strings.Contains(wa.sent[0], "500") || strings.Contains(wa.sent[0], "Restaurant menu") || strings.Contains(wa.sent[0], "お茶") {
		t.Fatalf("unexpected output: %v", wa.sent)
	}
}
