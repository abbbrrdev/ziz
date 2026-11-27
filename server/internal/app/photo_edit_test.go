package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/photoedit"
	"github.com/rauan/ziz/internal/store"
)

// fakeEditor is задача 38's photoedit.Editor fake — no network call, so
// every action and the daily limit are testable without an OPENAI_API_KEY.
type fakeEditor struct {
	image  []byte
	err    error
	calls  int
	gotReq photoedit.Request
}

func (f *fakeEditor) Edit(_ context.Context, req photoedit.Request) (photoedit.Result, error) {
	f.calls++
	f.gotReq = req
	if f.err != nil {
		return photoedit.Result{}, f.err
	}
	return photoedit.Result{Image: f.image, MIME: "image/png"}, nil
}

func newPhotoEditTestApp(t *testing.T, editor photoedit.Editor, perDay int) (*app, *photoEditManager, *fakeDocumentChannel) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{Location: loc, PhotoEdit: true, PhotoEditPerDay: perDay}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: st, actions: actions}
	ch := &fakeDocumentChannel{}
	r := router{plugins: []Channel{ch}}
	pstore, err := photoedit.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	mgr := &photoEditManager{a: a, r: r, store: pstore, editor: editor, model: "gpt-image-1-mini", perDay: perDay}
	a.photoEdit = mgr
	return a, mgr, ch
}

// TestPhotoEditManagerHandlesEachProviderAction is задача 38: every caption
// from the task's own spec must detect its action and deliver a file.
func TestPhotoEditManagerHandlesEachProviderAction(t *testing.T) {
	cases := []struct {
		caption string
		action  photoedit.Action
	}{
		{"убери фон, пожалуйста", photoedit.RemoveBackground},
		{"сделай как рекламное фото товара на белом фоне", photoedit.WhiteBackground},
		{"улучши качество", photoedit.Enhance},
		{"сделай фото для резюме", photoedit.BusinessBackground},
	}
	for _, c := range cases {
		editor := &fakeEditor{image: []byte{1, 2, 3}}
		_, mgr, ch := newPhotoEditTestApp(t, editor, 10)
		if !mgr.MaybeHandle(context.Background(), "wa:1", []byte{9, 9}, "image/jpeg", c.caption) {
			t.Fatalf("%q: MaybeHandle returned false, want it to recognize the action", c.caption)
		}
		if editor.calls != 1 || editor.gotReq.Action != c.action {
			t.Fatalf("%q: editor calls=%d action=%v, want 1/%v", c.caption, editor.calls, editor.gotReq.Action, c.action)
		}
		if len(ch.docsData) != 1 || !strings.HasSuffix(ch.docsFilename[0], ".png") {
			t.Fatalf("%q: file not delivered: names=%v", c.caption, ch.docsFilename)
		}
	}
}

// TestPhotoEditManagerAddCaptionNeedsNoEditor — the caption is drawn by
// code (задача 38), so it must work even with the image-editing provider
// completely unconfigured.
func TestPhotoEditManagerAddCaptionNeedsNoEditor(t *testing.T) {
	_, mgr, ch := newPhotoEditTestApp(t, nil, 10)
	jpeg := solidJPEGFixture(t, 300, 200)
	if !mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", `добавь надпись "Скидка 50%"`) {
		t.Fatal("MaybeHandle returned false for an add_caption request")
	}
	if len(ch.docsData) != 1 {
		t.Fatalf("file not delivered: %v", ch.docsFilename)
	}
}

func TestPhotoEditManagerAddCaptionWithoutTextAsksAgain(t *testing.T) {
	_, mgr, ch := newPhotoEditTestApp(t, nil, 10)
	jpeg := solidJPEGFixture(t, 300, 200)
	if !mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", "добавь надпись") {
		t.Fatal("MaybeHandle returned false")
	}
	if len(ch.docsData) != 0 {
		t.Fatal("must not deliver a file with no caption text")
	}
	if len(ch.sent) == 0 || !strings.Contains(ch.sent[len(ch.sent)-1], "Не понял") {
		t.Fatalf("sent=%v, want a clear ask for the missing text", ch.sent)
	}
}

func TestPhotoEditManagerDailyLimit(t *testing.T) {
	editor := &fakeEditor{image: []byte{1}}
	_, mgr, ch := newPhotoEditTestApp(t, editor, 1)
	jpeg := solidJPEGFixture(t, 100, 100)
	mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", "улучши качество")
	if editor.calls != 1 || len(ch.docsData) != 1 {
		t.Fatalf("first edit should have run: calls=%d docs=%d", editor.calls, len(ch.docsData))
	}
	mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", "улучши качество")
	if editor.calls != 1 {
		t.Fatalf("editor called again after the daily limit: calls=%d", editor.calls)
	}
	if !strings.Contains(ch.sent[len(ch.sent)-1], "лимит") {
		t.Fatalf("sent=%v, want a limit message", ch.sent)
	}
}

// TestPhotoEditManagerRefusesExplicitFaceSwap is задача 38's explicit ban:
// not even a recognized action goes through if the caption also asks for
// something forbidden.
func TestPhotoEditManagerRefusesExplicitFaceSwap(t *testing.T) {
	editor := &fakeEditor{image: []byte{1}}
	_, mgr, ch := newPhotoEditTestApp(t, editor, 10)
	jpeg := solidJPEGFixture(t, 100, 100)
	if !mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", "убери фон и поменяй лицо на другое") {
		t.Fatal("MaybeHandle returned false, want a handled refusal")
	}
	if editor.calls != 0 {
		t.Fatal("must never call the editor for a refused request")
	}
	if len(ch.sent) == 0 || !strings.Contains(ch.sent[0], "Не могу") {
		t.Fatalf("sent=%v, want a refusal message", ch.sent)
	}
}

func TestPhotoEditManagerPropagatesEditorError(t *testing.T) {
	editor := &fakeEditor{err: errors.New("временная ошибка провайдера")}
	_, mgr, ch := newPhotoEditTestApp(t, editor, 10)
	jpeg := solidJPEGFixture(t, 100, 100)
	mgr.MaybeHandle(context.Background(), "wa:1", jpeg, "image/jpeg", "убери фон")
	if len(ch.docsData) != 0 {
		t.Fatal("must not deliver a file after a failed edit")
	}
	if !strings.Contains(ch.sent[len(ch.sent)-1], "Не получилось") {
		t.Fatalf("sent=%v, want an error message", ch.sent)
	}
}

func TestPhotoEditManagerIgnoresUnrelatedCaption(t *testing.T) {
	_, mgr, ch := newPhotoEditTestApp(t, nil, 10)
	if mgr.MaybeHandle(context.Background(), "wa:1", solidJPEGFixture(t, 50, 50), "image/jpeg", "это мой кот") {
		t.Fatal("an ordinary caption must not be treated as an edit request")
	}
	if len(ch.sent) != 0 || len(ch.docsData) != 0 {
		t.Fatal("must not touch the channel for a non-edit caption")
	}
}

func solidJPEGFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
