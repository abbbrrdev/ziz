package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendPhotoMultipart(t *testing.T) {
	want := []byte("png-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendPhoto" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			http.Error(w, "bad form", 400)
			return
		}
		if r.FormValue("chat_id") != "42" || r.FormValue("caption") != "Итог" {
			t.Errorf("fields=%v", r.Form)
		}
		f, _, err := r.FormFile("photo")
		if err != nil {
			t.Error(err)
			http.Error(w, "no photo", 400)
			return
		}
		defer f.Close()
		got, _ := io.ReadAll(f)
		if string(got) != string(want) {
			t.Errorf("photo=%q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if err := c.SendPhoto(context.Background(), 42, want, "Итог"); err != nil {
		t.Fatal(err)
	}
}
