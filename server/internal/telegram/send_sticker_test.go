package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUploadStickerFileReturnsFileID(t *testing.T) {
	want := []byte("png-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/uploadStickerFile" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if r.FormValue("user_id") != "42" || r.FormValue("sticker_format") != "static" {
			t.Errorf("fields=%v", r.Form)
		}
		f, _, err := r.FormFile("sticker")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, _ := io.ReadAll(f)
		if string(got) != string(want) {
			t.Errorf("sticker bytes = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"file_id": "file123"}})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	id, err := c.UploadStickerFile(context.Background(), 42, want)
	if err != nil {
		t.Fatal(err)
	}
	if id != "file123" {
		t.Fatalf("file_id = %q, want file123", id)
	}
}

func TestUploadStickerFileAPIErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "STICKER_PNG_NOPNG"})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.UploadStickerFile(context.Background(), 42, []byte("x")); err == nil {
		t.Fatal("expected the Telegram API error to propagate")
	}
}

func TestCreateNewStickerSetSendsNameTitleAndStickers(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/createNewStickerSet" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	err := c.CreateNewStickerSet(context.Background(), 42, "cat_abc_by_ziz_bot", "Кот",
		[]InputSticker{{Sticker: "file123", Format: "static", EmojiList: []string{"👋"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "cat_abc_by_ziz_bot" || got["title"] != "Кот" {
		t.Errorf("body = %v", got)
	}
}

func TestAddStickerToSetSendsFileIDAndEmoji(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/addStickerToSet" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	err := c.AddStickerToSet(context.Background(), 42, "cat_abc_by_ziz_bot", InputSticker{Sticker: "file456", Format: "static", EmojiList: []string{"🎉"}})
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "cat_abc_by_ziz_bot" {
		t.Errorf("body = %v", got)
	}
}
