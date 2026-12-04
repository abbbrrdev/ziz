package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
)

func TestSmartRouting(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	m.a.cfg.DataDir = t.TempDir()
	m.a.cfg.SecretKey = []byte("01234567890123456789012345678901")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m.a.clock = func() time.Time { return now }
	m.smartLoad()
	t.Setenv("ZIZ_GROUP_SMART_THRESHOLD", "0.8")
	confidence, addressed, status := 0.9, true, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, fmt.Sprintf(`{"addressed":%t,"confidence":%g}`, addressed, confidence))
	}))
	defer srv.Close()
	m.a.cfg.LocalURL, m.a.cfg.LocalModel = srv.URL, "local"
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}, Text: "А дальше?"}
	route := func() (bool, bool) { return m.smartRoute(context.Background(), ch, msg) }
	msg.ReplyToZiz = true
	if ok, _ := route(); !ok {
		t.Fatal("reply to assistant was ignored")
	}
	msg.ReplyToZiz = false
	m.smartAnswered(msg, false)
	now = now.Add(10 * time.Minute)
	if ok, continuation := route(); !ok || !continuation {
		t.Fatal("continuation within ten minutes was ignored")
	}
	now = now.Add(time.Second)
	addressed = false
	if ok, _ := route(); ok {
		t.Fatal("ordinary chatter was routed")
	}
	addressed, status = true, http.StatusInternalServerError
	if ok, _ := route(); ok {
		t.Fatal("local model failure should ignore unaddressed text")
	}
	msg.AddressedToZiz = true
	if ok, _ := route(); !ok {
		t.Fatal("explicit address should work during local model failure")
	}
	msg.AddressedToZiz, status = false, http.StatusOK
	m.smartAnswered(msg, true)
	msg.Text = "не тебе"
	if ok, _ := route(); ok {
		t.Fatal("correction was routed")
	}
	msg.Text = "А дальше?"
	confidence = 0.9
	if ok, _ := route(); ok {
		t.Fatal("penalty did not raise classification threshold")
	}
	confidence = 0.96
	if ok, _ := route(); !ok {
		t.Fatal("high confidence continuation rejected after penalty")
	}
}

func TestSmartStateEncryptedPersistence(t *testing.T) {
	m, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	m.a.cfg.DataDir = t.TempDir()
	m.a.cfg.SecretKey = []byte("01234567890123456789012345678901")
	m.smartLoad()
	msg := group.Message{GroupID: "tgg:secret-group", Author: group.Author{ID: "tg:secret-author"}}
	m.smartAnswered(msg, true)
	data, err := os.ReadFile(filepath.Join(m.a.cfg.DataDir, "group_smart.json.enc"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(msg.GroupID)) || bytes.Contains(data, []byte(msg.Author.ID)) {
		t.Fatal("smart state stored in plaintext")
	}
	m.smartLoad()
	s := m.smart[msg.GroupID]
	if s == nil || s.LastAuthor != msg.Author.ID || !s.Unsolicited || s.LastReply.IsZero() {
		t.Fatalf("restored state = %#v", s)
	}
}
