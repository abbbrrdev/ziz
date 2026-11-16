package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendDocumentMultipartUsesRealFilename(t *testing.T) {
	want := []byte("xlsx-bytes")
	var gotFilename string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendDocument" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			http.Error(w, "bad form", 400)
			return
		}
		if r.FormValue("chat_id") != "42" {
			t.Errorf("fields=%v", r.Form)
		}
		f, header, err := r.FormFile("document")
		if err != nil {
			t.Error(err)
			http.Error(w, "no document", 400)
			return
		}
		defer f.Close()
		gotFilename = header.Filename
		got, _ := io.ReadAll(f)
		if string(got) != string(want) {
			t.Errorf("document=%q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if err := c.SendDocument(context.Background(), 42, "Расходы ноябрь 2026.xlsx", want); err != nil {
		t.Fatal(err)
	}
	if gotFilename != "Расходы ноябрь 2026.xlsx" {
		t.Fatalf("filename = %q, want Cyrillic name preserved", gotFilename)
	}
}

func TestSendDocumentAPIErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "bad request"})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if err := c.SendDocument(context.Background(), 42, "x.docx", []byte("x")); err == nil {
		t.Fatal("expected the Telegram API error to propagate")
	}
}

func TestSendVoiceUsesTelegramSendVoiceEndpoint(t *testing.T) {
	data := []byte("OggS-fake-opus")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendVoice" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if r.FormValue("chat_id") != "42" {
			t.Errorf("chat_id=%s", r.FormValue("chat_id"))
		}
		f, header, err := r.FormFile("voice")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, _ := io.ReadAll(f)
		if header.Filename != "voice.ogg" || string(got) != string(data) {
			t.Errorf("file=%s data=%q", header.Filename, got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	c := &Client{Token: "token", BaseURL: srv.URL, HTTP: srv.Client()}
	if err := c.SendVoice(context.Background(), 42, data); err != nil {
		t.Fatal(err)
	}
}
