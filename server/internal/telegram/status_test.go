package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusSendAndEdit(t *testing.T) {
	var paths []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body["chat_id"] != float64(42) || body["parse_mode"] != nil {
			t.Errorf("body = %#v", body)
		}
		switch len(paths) {
		case 1:
			if body["text"] != "<working>" {
				t.Errorf("body = %#v", body)
			}
		case 2:
			if body["message_id"] != float64(17) || body["text"] != "done" {
				t.Errorf("body = %#v", body)
			}
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":17}}`)
	}))
	defer s.Close()
	c := New("test-token", nil)
	c.BaseURL = s.URL
	id, err := c.SendStatus(context.Background(), 42, "<working>")
	if err != nil || id != 17 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if err := c.EditStatus(context.Background(), 42, id, "done"); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || !strings.HasSuffix(paths[0], "/sendMessage") || !strings.HasSuffix(paths[1], "/editMessageText") {
		t.Fatalf("paths: %v", paths)
	}
}

func TestStatusRejectsInvalidAndRedactsErrors(t *testing.T) {
	const token = "secret-token"
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, token)
	}))
	defer s.Close()
	c := New(token, nil)
	c.BaseURL = s.URL
	for _, text := range []string{"", strings.Repeat("😀", 2049), string([]byte{0xff})} {
		if _, err := c.SendStatus(context.Background(), 1, text); err == nil {
			t.Fatal("expected invalid text error")
		}
	}
	if err := c.EditStatus(context.Background(), 1, 0, "x"); err == nil {
		t.Fatal("expected invalid ID error")
	}
	if calls != 0 {
		t.Fatalf("invalid input made %d requests", calls)
	}
	_, err := c.SendStatus(context.Background(), 1, "x")
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("error: %v", err)
	}
}
