package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestExpiredSessionReconnectsOnce(t *testing.T) {
	var mu sync.Mutex
	var generation, attempts, executed int
	expired := false
	alwaysExpire := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if req.Method == "initialize" {
			if r.Header.Get("Mcp-Session-Id") != "" {
				t.Error("initialize carried old session")
			}
			generation++
			w.Header().Set("Mcp-Session-Id", fmt.Sprintf("session-%d", generation))
		} else if (req.Method == "tools/call" && (expired || alwaysExpire)) || r.Header.Get("Mcp-Session-Id") != fmt.Sprintf("session-%d", generation) {
			if req.Method == "tools/call" {
				attempts++
			}
			expired = false
			http.Error(w, "Unknown mcp-session-id", http.StatusNotFound)
			return
		}
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if req.Method == "tools/call" {
			attempts++
			executed++
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"ok"}]}}`, *req.ID)
	}))
	defer srv.Close()
	c := New("browser", srv.URL, "")
	c.HTTP = srv.Client()
	if err := c.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	expired = true
	mu.Unlock()
	got, err := c.CallTool(context.Background(), "start", nil)
	if err != nil || got != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
	mu.Lock()
	if generation != 2 || attempts != 2 || executed != 1 {
		t.Fatalf("generation=%d attempts=%d executed=%d", generation, attempts, executed)
	}
	alwaysExpire = true
	mu.Unlock()
	if _, err := c.CallTool(context.Background(), "start", nil); err == nil {
		t.Fatal("expected error after one retry")
	}
	mu.Lock()
	defer mu.Unlock()
	// A second 404 is returned without a second reconnect.
	if generation != 3 || attempts != 4 || executed != 1 {
		t.Fatalf("generation=%d attempts=%d executed=%d", generation, attempts, executed)
	}
}

func TestInvalidInitializePreservesSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Mcp-Session-Id", "invalid-new")
		fmt.Fprint(w, `{invalid`)
	}))
	defer srv.Close()
	c := New("test", srv.URL, "")
	c.HTTP = srv.Client()
	c.sessionID.Store("old")
	if err := c.Initialize(context.Background()); err == nil {
		t.Fatal("expected decode error")
	}
	if c.currentSession() != "old" {
		t.Fatalf("session changed: %s", c.currentSession())
	}
}
