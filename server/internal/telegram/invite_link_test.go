package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateChatInviteLinkSendsChatIDAndParsesLink(t *testing.T) {
	var method string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{"invite_link":"https://t.me/+abc123"}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	link, err := c.CreateChatInviteLink(context.Background(), -1001, "Футбол Астана")
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://t.me/+abc123" {
		t.Fatalf("link = %q", link)
	}
	if !strings.Contains(method, "createChatInviteLink") {
		t.Fatalf("method = %q", method)
	}
	if sent["chat_id"].(float64) != -1001 || sent["name"] != "Футбол Астана" {
		t.Fatalf("sent = %+v", sent)
	}
}

func TestCreateChatInviteLinkSurfacesNotEnoughRights(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: not enough rights to manage chat invite link"}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	if _, err := c.CreateChatInviteLink(context.Background(), -1001, ""); err == nil || !strings.Contains(err.Error(), "not enough rights") {
		t.Fatalf("err = %v", err)
	}
}
