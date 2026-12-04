package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroupAdministrators(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/botTOKEN/getChatAdministrators" {
			t.Errorf("path: %s", r.URL.Path)
		}
		var request struct {
			ChatID int64 `json:"chat_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ChatID != -123 {
			t.Errorf("request: %+v, %v", request, err)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":[{"user":{"id":42,"first_name":"Аня"}},{"user":{"id":43,"is_bot":true}},{"user":{"id":44,"username":"bek"}}]}`)
	}))
	defer server.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = server.URL
	users, err := c.GroupAdministrators(context.Background(), -123)
	if err != nil || len(users) != 2 || users[0].ID != 42 || users[0].FirstName != "Аня" || users[1].ID != 44 || users[1].Username != "bek" {
		t.Fatalf("users = %+v, err = %v", users, err)
	}
}
