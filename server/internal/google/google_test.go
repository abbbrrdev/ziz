package google

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testPublicURL(p string) string { return "https://ziz.example.kz" + p }

func testKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// fakeOAuth plays Google's token endpoint: authorization_code exchange and
// refresh_token renewal, with a tiny bit of validation so a broken request
// would be caught.
func fakeOAuth(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("client_id") == "" || r.Form.Get("client_secret") == "" {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code_verifier") == "" {
				http.Error(w, `{"error":"invalid_grant","error_description":"missing verifier"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(tokenResponse{
				AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresIn: 3600,
				Scope: ScopeGmailReadonly + " " + ScopeGmailCompose,
			})
		case "refresh_token":
			if r.Form.Get("refresh_token") != "refresh-1" {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(tokenResponse{AccessToken: "access-2", ExpiresIn: 3600, Scope: ScopeGmailReadonly})
		default:
			http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
		}
	}))
}

func newTestService(t *testing.T, dir, tokenURL string) *Service {
	t.Helper()
	cfg := Config{ClientID: "client-1", ClientSecret: "secret-1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}
	s, err := Open(dir, cfg, testKey(), testPublicURL)
	if err != nil {
		t.Fatal(err)
	}
	s.TokenEndpoint = tokenURL
	return s
}

func TestConnectURL(t *testing.T) {
	s := newTestService(t, t.TempDir(), "http://unused")
	raw, err := s.Connect("tg:1", []string{ScopeGmailReadonly, ScopeGmailCompose})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "https://ziz.example.kz/oauth/google/start/") {
		t.Fatalf("Connect must return a short start link, not Google's own URL: %s", raw)
	}
	state := stateFromStart(t, raw)

	full, ok := s.ResolveStart(state)
	if !ok {
		t.Fatal("ResolveStart should find the state Connect just created")
	}
	u, err := url.Parse(full)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != "client-1" || q.Get("code_challenge") == "" || q.Get("state") != state {
		t.Fatalf("missing/mismatched params: %s", full)
	}
	if q.Get("code_challenge_method") != "S256" {
		t.Fatalf("want S256, got %s", q.Get("code_challenge_method"))
	}
	if q.Get("prompt") != "consent" {
		t.Fatal("first connect should request consent to get a refresh token")
	}
	if q.Get("include_granted_scopes") != "true" {
		t.Fatal("must request incremental scopes")
	}
	// the actual bug this guards against: three back-to-back scope URLs in
	// one query value must round-trip untouched, not get merged/garbled.
	wantScope := "openid email " + ScopeGmailReadonly + " " + ScopeGmailCompose
	if q.Get("scope") != wantScope {
		t.Fatalf("scope = %q, want %q", q.Get("scope"), wantScope)
	}

	if _, ok := s.ResolveStart("not-a-real-state"); ok {
		t.Fatal("an unknown state must not resolve")
	}
}

// stateFromStart extracts the state from a short /oauth/google/start/<state>
// link — it lives in the path now, not the query string.
func stateFromStart(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if state == "" {
		t.Fatalf("no state in %s", raw)
	}
	return state
}

func TestConnectCallbackRoundTrip(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	dir := t.TempDir()
	s := newTestService(t, dir, oauth.URL)

	raw, err := s.Connect("tg:1", []string{ScopeGmailReadonly})
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, raw)

	handle, _, err := testCallback(s, context.Background(), "the-code", state)
	if err != nil {
		t.Fatal(err)
	}
	if handle != "tg:1" {
		t.Fatalf("got handle %q", handle)
	}
	if !s.Connected("tg:1") {
		t.Fatal("should be connected")
	}
	if !s.HasScopes("tg:1", []string{ScopeGmailReadonly, ScopeGmailCompose}) {
		t.Fatal("should have both scopes the fake server granted")
	}

	// reopening the store with the same key must decrypt the token back.
	s2 := newTestService(t, dir, oauth.URL)
	if !s2.Connected("tg:1") {
		t.Fatal("token should survive reopening data/google.json")
	}
	tok, err := s2.Token(context.Background(), "tg:1")
	if err != nil || tok != "access-1" {
		t.Fatalf("got %q %v", tok, err)
	}
}

func TestCallbackUnknownOrReusedState(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	s := newTestService(t, t.TempDir(), oauth.URL)

	if _, _, err := testCallback(s, context.Background(), "code", "nonsense-state"); err == nil {
		t.Fatal("expected error for unknown state")
	}

	raw, _ := s.Connect("tg:1", []string{ScopeGmailReadonly})
	state := stateFromStart(t, raw)
	if _, _, err := testCallback(s, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	// state must not be reusable (CSRF / replay protection)
	if _, _, err := testCallback(s, context.Background(), "code", state); err == nil {
		t.Fatal("expected error reusing a consumed state")
	}
}

func TestTokenRefreshesWhenExpired(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	s := newTestService(t, t.TempDir(), oauth.URL)
	raw, _ := s.Connect("tg:1", []string{ScopeGmailReadonly})
	state := stateFromStart(t, raw)
	if _, _, err := testCallback(s, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	fixed := time.Now().Add(2 * time.Hour) // past the 1h expiry fakeOAuth set
	s.now = func() time.Time { return fixed }
	tok, err := s.Token(context.Background(), "tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if tok != "access-2" {
		t.Fatalf("expected refreshed token, got %q", tok)
	}
}

func TestInvalidGrantDisablesRefreshUntilReconnect(t *testing.T) {
	var refreshCalls, authCalls atomic.Int32
	allScopes := strings.Join([]string{ScopeGmailReadonly, ScopeCalendarEvents, ScopeTasks, ScopeClassroomCourses, ScopeClassroomCourseWorkMe}, " ")
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			n := authCalls.Add(1)
			_ = json.NewEncoder(w).Encode(tokenResponse{AccessToken: "access-new", RefreshToken: "refresh-new", ExpiresIn: 3600, Scope: allScopes, Error: ""})
			if n == 1 { // the initial grant has a one-hour expiry; the test clock advances past it
				return
			}
		case "refresh_token":
			refreshCalls.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"revoked"}`))
		default:
			t.Errorf("grant_type=%q", r.Form.Get("grant_type"))
		}
	}))
	defer oauth.Close()
	dir := t.TempDir()
	s := newTestService(t, dir, oauth.URL)
	scopes := []string{ScopeGmailReadonly, ScopeCalendarEvents, ScopeTasks, ScopeClassroomCourses, ScopeClassroomCourseWorkMe}
	link, err := s.Connect("tg:1", scopes)
	if err != nil {
		t.Fatal(err)
	}
	state := stateFromStart(t, link)
	if _, _, err := testCallback(s, context.Background(), "initial", state); err != nil {
		t.Fatal(err)
	}

	fixed := time.Now().Add(2 * time.Hour)
	s.now = func() time.Time { return fixed }
	var notices atomic.Int32
	s.SetInvalidGrantHandler(func(_ context.Context, handle string) {
		if handle != "tg:1" {
			t.Errorf("handler handle=%q", handle)
		}
		notices.Add(1)
	})
	if _, err := s.Token(context.Background(), "tg:1"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("first refresh err=%v", err)
	}
	if s.Connected("tg:1") || len(s.Handles()) != 0 || s.HasScopes("tg:1", []string{ScopeTasks}) {
		t.Fatal("invalid grant must no longer be treated as connected or polled")
	}
	if _, err := s.Token(context.Background(), "tg:1"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("second refresh err=%v", err)
	}
	if refreshCalls.Load() != 1 || notices.Load() != 1 {
		t.Fatalf("refreshes=%d notices=%d", refreshCalls.Load(), notices.Load())
	}
	reopened := newTestService(t, dir, oauth.URL)
	if _, err := reopened.Token(context.Background(), "tg:1"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("reopened token err=%v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("restart repeated refresh: %d calls", refreshCalls.Load())
	}

	state = stateFromStart(t, mustReconnect(t, s, "tg:1"))
	if !s.ReconnectPending(state) {
		t.Fatal("reconnect callback wasn't marked")
	}
	if _, _, err := testCallback(s, context.Background(), "reauth", state); err != nil {
		t.Fatal(err)
	}
	if !s.Connected("tg:1") || len(s.Handles()) != 1 {
		t.Fatal("successful reauthorization did not restore connection")
	}
	if token, err := s.Token(context.Background(), "tg:1"); err != nil || token != "access-new" {
		t.Fatalf("token=%q err=%v", token, err)
	}
}

func mustReconnect(t *testing.T, s *Service, handle string) string {
	t.Helper()
	link, err := s.Reconnect(handle)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func TestDisconnect(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	s := newTestService(t, t.TempDir(), oauth.URL)
	var revoked atomic.Int32
	revoke := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("token") != "refresh-1" {
			t.Fatalf("revoked token = %q", r.Form.Get("token"))
		}
		revoked.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer revoke.Close()
	s.RevokeEndpoint = revoke.URL
	raw, _ := s.Connect("tg:1", []string{ScopeGmailReadonly})
	state := stateFromStart(t, raw)
	if _, _, err := testCallback(s, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	if err := s.Disconnect(context.Background(), "tg:1"); err != nil {
		t.Fatal(err)
	}
	if s.Connected("tg:1") {
		t.Fatal("should be disconnected")
	}
	if revoked.Load() != 1 {
		t.Fatalf("revoke requests = %d", revoked.Load())
	}
}

func TestOpenRequiresKey(t *testing.T) {
	if _, err := Open(t.TempDir(), Config{}, nil, testPublicURL); err == nil {
		t.Fatal("expected error without a secret key")
	}
}

func TestOpenRejectsWrongKey(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	dir := t.TempDir()
	s := newTestService(t, dir, oauth.URL)
	raw, _ := s.Connect("tg:1", []string{ScopeGmailReadonly})
	state := stateFromStart(t, raw)
	if _, _, err := testCallback(s, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	wrongKey := testKey()
	wrongKey[0] ^= 1
	if _, err := Open(dir, Config{}, wrongKey, testPublicURL); err == nil {
		t.Fatal("expected decrypt failure with the wrong ZIZ_SECRET_KEY")
	}
}

func TestGoogleJSONFileIsEncrypted(t *testing.T) {
	oauth := fakeOAuth(t)
	defer oauth.Close()
	dir := t.TempDir()
	s := newTestService(t, dir, oauth.URL)
	raw, _ := s.Connect("tg:1", []string{ScopeGmailReadonly})
	state := stateFromStart(t, raw)
	if _, _, err := testCallback(s, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "google.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "refresh-1") || strings.Contains(string(b), "access-1") {
		t.Fatalf("token values must not appear in plaintext on disk: %s", b)
	}
}

func testCallback(s *Service, ctx context.Context, code, state string) (string, []string, error) {
	_, binding, _ := s.BeginAuthorization(state)
	return s.Callback(ctx, code, state, binding)
}
