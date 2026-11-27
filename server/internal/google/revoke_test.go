package google

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRevokeGenerationFailureRetryAndStale(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	dir := t.TempDir()
	s := newTestService(t, dir, oauth.URL)
	raw, err := s.Connect("tg:1", []string{ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = testCallback(s, context.Background(), "code", stateFromStart(t, raw)); err != nil {
		t.Fatal(err)
	}
	generation, err := s.Generation("tg:1")
	if err != nil || generation == "" {
		t.Fatalf("generation: %q %v", generation, err)
	}
	requests, status := 0, http.StatusServiceUnavailable
	revoke := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("token") != "refresh-1" {
			t.Error("incorrect revoke token")
		}
		w.WriteHeader(status)
	}))
	defer revoke.Close()
	s.RevokeEndpoint = revoke.URL
	if err := s.DisconnectGeneration(context.Background(), "tg:1", "old"); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("stale: %v", err)
	}
	if requests != 0 {
		t.Fatal("stale notice attempted revocation")
	}
	if err := s.DisconnectGeneration(context.Background(), "tg:1", generation); !errors.Is(err, ErrRevocationFailed) {
		t.Fatalf("failure: %v", err)
	}
	if s.Connected("tg:1") {
		t.Fatal("failed revoke left local grant active")
	}
	if _, err := s.Token(context.Background(), "tg:1"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("disabled token: %v", err)
	}
	s.mu.Lock()
	tok := s.tokens["tg:1"]
	s.mu.Unlock()
	if tok.RefreshToken == "" || !tok.RevocationPending {
		t.Fatal("no material for retry")
	}
	reopened := newTestService(t, dir, oauth.URL)
	if reopened.Connected("tg:1") {
		t.Fatal("failed revocation was not persisted")
	}
	if g, err := reopened.Generation("tg:1"); err != nil || g != generation {
		t.Fatal("retry generation was not persisted")
	}
	status = http.StatusOK
	if err := s.DisconnectGeneration(context.Background(), "tg:1", generation); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d", requests)
	}
	if _, err := s.Generation("tg:1"); err == nil {
		t.Fatal("revoked grant remained")
	}
}
