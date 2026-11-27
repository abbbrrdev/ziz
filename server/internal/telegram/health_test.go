package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLastSuccessfulPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"result":[]}`))
	}))
	defer server.Close()
	c := New("TOKEN", nil)
	c.BaseURL = server.URL
	if !c.LastSuccessfulPoll().IsZero() {
		t.Fatal("initial time must be zero")
	}
	done := make(chan struct{})
	go func() {
		for range c.Poll(ctx, time.Time{}) {
		}
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for c.LastSuccessfulPoll().IsZero() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if c.LastSuccessfulPoll().IsZero() {
		t.Fatal("successful empty response was not recorded")
	}
}
