package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/imagegen"
	"github.com/rauan/ziz/internal/sticker"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/usage"
)

type fakeImageProvider struct {
	calls int
	err   error
}

func (f *fakeImageProvider) Generate(context.Context, imagegen.Request) (imagegen.Image, error) {
	f.calls++
	if f.err != nil {
		return imagegen.Image{}, f.err
	}
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	for y := range 1024 {
		for x := range 1024 {
			img.Set(x, y, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return imagegen.Image{PNG: buf.Bytes(), Width: 1024, Height: 1024}, nil
}

func newStickersTestApp(t *testing.T, provider imagegen.Provider) (*app, *stickerManager) {
	t.Helper()
	store, err := sticker.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	usageStore, err := usage.Open(t.TempDir(), usage.Options{SecretKey: make([]byte, 32), })
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		cfg:   &config.Config{Location: time.UTC},
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		usage: usageStore,
	}
	m := &stickerManager{a: a, store: store, provider: provider, model: "gpt-image-1-mini", perDay: 2}
	return a, m
}

func TestStickerManagerCreateDeliversFilesOnNonTelegramChannel(t *testing.T) {
	provider := &fakeImageProvider{}
	a, m := newStickersTestApp(t, provider)
	wa := &fakeDocumentChannel{}
	m.r = router{plugins: []Channel{wa}}
	_ = a

	result, err := m.Create(context.Background(), "wa:7701@s.whatsapp.net", "кот в шапке-тымаке", 6)
	if err != nil {
		t.Fatal(err)
	}
	if result.Count != 6 || result.TelegramLink != "" {
		t.Fatalf("result = %#v", result)
	}
	if provider.calls != 6 {
		t.Fatalf("provider.calls = %d, want 6", provider.calls)
	}
	if len(wa.docsFilename) != 6 || wa.docsFilename[0] != "sticker_1.png" {
		t.Fatalf("delivered files = %v", wa.docsFilename)
	}
}

func TestStickerManagerCreateRefusesForbiddenTopic(t *testing.T) {
	_, m := newStickersTestApp(t, &fakeImageProvider{})
	m.r = router{plugins: []Channel{&fakeDocumentChannel{}}}
	if _, err := m.Create(context.Background(), "wa:7701@s.whatsapp.net", "стикеры с Пикачу", 6); err != sticker.ErrForbidden {
		t.Fatalf("err = %v, want ErrForbidden", err)
	}
}

func TestStickerManagerCreateEnforcesDailyLimit(t *testing.T) {
	_, m := newStickersTestApp(t, &fakeImageProvider{})
	m.r = router{plugins: []Channel{&fakeDocumentChannel{}}}
	ctx := context.Background()
	for range 2 {
		if _, err := m.Create(ctx, "wa:7701@s.whatsapp.net", "кот", 6); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Create(ctx, "wa:7701@s.whatsapp.net", "собака", 6); err == nil {
		t.Fatal("expected the daily limit to be enforced")
	}
}

func TestStickerManagerCreateWithoutProviderIsUnsupported(t *testing.T) {
	_, m := newStickersTestApp(t, nil)
	if _, err := m.Create(context.Background(), "wa:7701@s.whatsapp.net", "кот", 6); err != imagegen.ErrUnsupported {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestStickerManagerCreateOnTelegramUploadsAndCreatesSet(t *testing.T) {
	var uploaded int
	var createdName, createdTitle string
	var added int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/uploadStickerFile"):
			uploaded++
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"file_id": "file" + strings.Repeat("x", uploaded)}})
		case strings.HasSuffix(r.URL.Path, "/createNewStickerSet"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			createdName, _ = body["name"].(string)
			createdTitle, _ = body["title"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case strings.HasSuffix(r.URL.Path, "/addStickerToSet"):
			added++
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	provider := &fakeImageProvider{}
	a, m := newStickersTestApp(t, provider)
	a.telegramBot = "ziz_bot"
	m.r = router{tg: &telegram.Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}}

	result, err := m.Create(context.Background(), "tg:42", "кот в шапке-тымаке", 6)
	if err != nil {
		t.Fatal(err)
	}
	if uploaded != 6 {
		t.Errorf("uploaded = %d, want 6", uploaded)
	}
	if added != 5 {
		t.Errorf("added = %d, want 5 (first sticker goes in createNewStickerSet)", added)
	}
	if createdTitle != "кот в шапке-тымаке" {
		t.Errorf("title = %q", createdTitle)
	}
	if !strings.HasSuffix(createdName, "_by_ziz_bot") {
		t.Errorf("name = %q, want it to end with _by_ziz_bot", createdName)
	}
	if result.TelegramLink != "t.me/addstickers/"+createdName {
		t.Errorf("link = %q", result.TelegramLink)
	}
}

func TestStickerSetNameIsLegalAndUnique(t *testing.T) {
	a := stickerSetName("Кот в шапке-тымаке!", "ziz_bot")
	b := stickerSetName("Кот в шапке-тымаке!", "ziz_bot")
	if a == b {
		t.Error("expected two calls to produce different names (random suffix)")
	}
	for _, name := range []string{a, b} {
		if len(name) > 64 {
			t.Errorf("name %q exceeds 64 chars", name)
		}
		if !strings.HasSuffix(name, "_by_ziz_bot") {
			t.Errorf("name %q must end with _by_ziz_bot", name)
		}
		for _, r := range name {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
				t.Errorf("name %q has illegal rune %q", name, r)
			}
		}
	}
}
