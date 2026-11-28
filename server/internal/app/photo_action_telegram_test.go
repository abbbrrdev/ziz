package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photoaction"
	"github.com/rauan/ziz/internal/telegram"
)

func TestPhotoActionTelegramForeignMenuUsesUserLanguage(t *testing.T) {
	var messages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var body struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode Telegram request: %v", err)
			} else {
				messages = append(messages, body.Text)
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	a, _, _, _, _, _ := newPhotoTestApp(t)
	a.cfg.PhotoActions = true
	const owner = "tg:42"
	if err := a.store.SetLang(owner, "ru"); err != nil {
		t.Fatal(err)
	}
	tg := telegram.New("token", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL
	r := router{tg: tg}
	rich := newRichManager(a, r, nil)
	model := &scriptedLLM{resps: []*claude.Response{
		{Content: []claude.Block{{Type: "text", Text: `{"kind":"foreign","confidence":0.95,"fields":{"description":"Restaurant menu listing tempura and fried dishes with prices.","translation":"お茶 — tea — 500 yen; 天ぷら — tempura — 900 yen","recommendations":["tea","tempura"]}}`}}},
		{Content: []claude.Block{{Type: "text", Text: "Напитки:\nЧай — горячий напиток — 500 иен.\nГорячие блюда:\nТемпура — овощи в кляре — 900 иен.\nПопробуйте чай и темпуру."}}},
	}}
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	m.actionClassifier = photoaction.New(model)
	m.Incoming(context.Background(), owner, photoFixture(t), "image/png", "")

	if len(messages) != 1 {
		t.Fatalf("Telegram messages = %v, want one", messages)
	}
	for _, want := range []string{"Напитки", "Чай", "500", "Темпура", "900"} {
		if !strings.Contains(messages[0], want) {
			t.Errorf("Telegram message missing %q: %q", want, messages[0])
		}
	}
	for _, forbidden := range []string{"Restaurant menu", "description", "お茶"} {
		if strings.Contains(messages[0], forbidden) {
			t.Errorf("Telegram message contains %q: %q", forbidden, messages[0])
		}
	}
}
