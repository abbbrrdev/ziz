package claude

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateRetriesOverload(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("missing headers")
		}
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "m" || req.MaxTokens != 10 {
			t.Errorf("bad request %+v", req)
		}
		if calls == 1 {
			w.WriteHeader(529)
			return
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"привет"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	c := New("k", "m")
	c.BaseURL = srv.URL
	resp, err := c.Create(context.Background(), Request{MaxTokens: 10, Messages: []Message{UserText("hi")}})
	if err != nil || resp.Text() != "привет" || calls != 2 {
		t.Fatalf("resp=%v err=%v calls=%d", resp, err, calls)
	}
}

func TestCreateNoRetryOn400(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
	}))
	defer srv.Close()
	c := New("k", "m")
	c.BaseURL = srv.URL
	if _, err := c.Create(context.Background(), Request{MaxTokens: 1}); err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
