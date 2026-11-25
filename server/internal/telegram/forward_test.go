package telegram

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestPollMarksForwardedMessage checks that a message carrying Telegram's
// own forward_origin field (Bot API 7.0+, the modern replacement for the
// deprecated forward_from/forward_from_chat) comes out with Forwarded=true,
// while an ordinary message — even one that merely quotes or replies to
// another — stays false. internal/app relies on this flag to treat the
// text as something to understand, not a direct request (see
// internal/app/forward.go).
func TestPollMarksForwardedMessage(t *testing.T) {
	now := time.Now().Unix()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"message":{"message_id":1,"date":` + itoa(now) + `,"text":"го в кино в субботу в 19:00","forward_origin":{"type":"user","date":` + itoa(now-60) + `,"sender_user":{"id":99,"first_name":"Друг"}},"chat":{"id":1,"type":"private"},"from":{"id":1}}},
			{"update_id":2,"message":{"message_id":2,"date":` + itoa(now) + `,"text":"привет, как дела","chat":{"id":1,"type":"private"},"from":{"id":1}}},
			{"update_id":3,"message":{"message_id":3,"date":` + itoa(now) + `,"text":"отвечаю на вопрос","reply_to_message":{"message_id":2,"text":"привет, как дела","from":{"id":1}},"chat":{"id":1,"type":"private"},"from":{"id":1}}}
		]}`))
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-10*time.Minute)) {
		got = append(got, m)
		if len(got) == 3 {
			break
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d messages, want 3: %+v", len(got), got)
	}
	if !got[0].Forwarded {
		t.Fatalf("message with forward_origin must be Forwarded=true, got %+v", got[0])
	}
	if got[1].Forwarded {
		t.Fatalf("an ordinary message must stay Forwarded=false, got %+v", got[1])
	}
	if got[2].Forwarded {
		t.Fatalf("a reply is not a forward, got %+v", got[2])
	}
}
