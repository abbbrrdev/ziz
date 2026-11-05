package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPollAndSend(t *testing.T) {
	now := time.Now().Unix()
	var mu sync.Mutex
	var offsets []float64
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/botTOKEN/getUpdates"):
			offsets = append(offsets, body["offset"].(float64))
			if len(offsets) > 1 {
				w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
			w.Write([]byte(`{"ok":true,"result":[
				{"update_id":10,"message":{"date":` + itoa(now-3600) + `,"text":"старое","chat":{"id":1,"type":"private"},"from":{"id":1}}},
				{"update_id":11,"message":{"date":` + itoa(now) + `,"text":"в группе","chat":{"id":-5,"type":"group"},"from":{"id":1}}},
				{"update_id":12,"message":{"date":` + itoa(now) + `,"chat":{"id":1,"type":"private"},"from":{"id":1}}},
				{"update_id":13,"message":{"date":` + itoa(now) + `,"text":"хочу в кино","chat":{"id":42,"type":"private"},"from":{"id":42,"username":"rauan","first_name":"Рауан"}}}
			]}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sent = append(sent, body)
			w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			w.Write([]byte(`{"ok":false,"error_code":404,"description":"Not Found"}`))
		}
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-10*time.Minute)) {
		got = append(got, m)
		break
	}
	if len(got) != 1 || got[0].ChatID != 42 || got[0].Username != "rauan" || got[0].Text != "хочу в кино" {
		t.Fatalf("got %+v", got)
	}

	long := strings.Repeat("я", 3000) // 6000 bytes → two messages
	if err := c.Send(context.Background(), 42, long); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || sent[0]["chat_id"].(float64) != 42 {
		t.Fatalf("sent %d messages", len(sent))
	}
	for _, s := range sent {
		if !utf8.ValidString(s["text"].(string)) {
			t.Fatal("split broke UTF-8")
		}
	}
}

func TestAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer srv.Close()
	c := New("bad", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	if _, err := c.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("err = %v", err)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
