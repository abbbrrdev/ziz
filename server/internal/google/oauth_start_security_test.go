package google

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartAtomicBindingAndExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := newTestService(t, t.TempDir(), "http://unused")
	s.now = func() time.Time { return now }
	raw, err := s.Connect("tg:1", []string{ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, raw)
	for i := 0; i < 2; i++ {
		if _, ok := s.ResolveStart(state); !ok {
			t.Fatal("preview consumed start")
		}
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	var binding string
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, b, ok := s.BeginAuthorization(state)
			if ok {
				wins.Add(1)
				mu.Lock()
				binding = b
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("successful starts: %d", wins.Load())
	}
	if _, ok := s.ResolveStart(state); ok {
		t.Fatal("spent start resolved")
	}
	if _, _, err := s.Callback(context.Background(), "code", state, "wrong"); err == nil {
		t.Fatal("wrong binding accepted")
	}
	s.mu.Lock()
	_, remains := s.pending[state]
	s.mu.Unlock()
	if !remains {
		t.Fatal("wrong binding consumed callback state")
	}
	if binding == "" {
		t.Fatal("missing binding")
	}
	now = now.Add(10 * time.Minute)
	if _, _, err := s.Callback(context.Background(), "code", state, binding); err == nil {
		t.Fatal("expired state accepted at boundary")
	}
}

func TestReconnectWithoutFreshRefreshTokenKeepsPreviousGrant(t *testing.T) {
	initial := fakeOAuth(t)
	defer initial.Close()
	s := newTestService(t, t.TempDir(), initial.URL)
	raw, err := s.Connect("tg:1", []string{ScopeCalendarEvents})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := testCallback(s, context.Background(), "code", stateFromStart(t, raw)); err != nil {
		t.Fatal(err)
	}
	oldGeneration, _ := s.Generation("tg:1")
	newEndpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"another-account","expires_in":3600}`))
	}))
	defer newEndpoint.Close()
	s.TokenEndpoint = newEndpoint.URL
	raw, err = s.Connect("tg:1", []string{ScopeCalendarEvents})
	if err != nil {
		t.Fatal(err)
	}
	full, _ := s.ResolveStart(stateFromStart(t, raw))
	if !strings.Contains(full, "prompt=consent") {
		t.Fatal("reconnect must request fresh consent")
	}
	if _, _, err := testCallback(s, context.Background(), "code", stateFromStart(t, raw)); err == nil {
		t.Fatal("accepted grant without new refresh token")
	}
	generation, _ := s.Generation("tg:1")
	token, err := s.Token(context.Background(), "tg:1")
	if err != nil || generation != oldGeneration || token != "access-1" {
		t.Fatal("previous grant was modified")
	}
}

func TestCallbackSaveFailureDoesNotActivateGrant(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	s := newTestService(t, t.TempDir(), oauth.URL)
	raw, err := s.Connect("tg:1", []string{ScopeCalendarEvents})
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(parent, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(parent, "google.json")
	if _, _, err := testCallback(s, context.Background(), "code", stateFromStart(t, raw)); err == nil {
		t.Fatal("expected save failure")
	}
	if s.Connected("tg:1") {
		t.Fatal("failed save left an active grant")
	}
}
