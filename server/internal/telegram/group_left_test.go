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
	"time"
)

func TestGroupMemberEventLeftAndRoleChanges(t *testing.T) {
	for _, tt := range []struct {
		status, chat                          string
		enabled, wantLeft, wantJoined, wantOK bool
	}{
		{"left", "group", true, true, false, true},
		{"kicked", "supergroup", true, true, false, true},
		{"administrator", "group", true, false, true, true},
		{"member", "group", true, false, true, true},
		{"left", "private", true, false, false, false},
		{"left", "group", false, false, false, false},
		{"restricted", "group", true, false, false, false},
	} {
		var u tgUpdate
		raw := `{"my_chat_member":{"chat":{"id":-123,"type":"` + tt.chat + `"},"new_chat_member":{"status":"` + tt.status + `"}}}`
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		event, ok := groupMemberEvent(u, tt.enabled)
		if ok != tt.wantOK || event.GroupLeft != tt.wantLeft || event.Joined != tt.wantJoined {
			t.Errorf("%s/%s: got %+v ok=%v", tt.status, tt.chat, event, ok)
		}
	}
}

func TestPollYieldsGroupLeft(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":1,"my_chat_member":{"chat":{"id":-123,"type":"supergroup"},"new_chat_member":{"status":"left"}}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("token", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	c.IncludeGroups = true
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for event := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		if !event.GroupLeft || event.ChatID != -123 {
			t.Fatalf("unexpected event %+v", event)
		}
		return
	}
	t.Fatal("missing group-left event")
}
