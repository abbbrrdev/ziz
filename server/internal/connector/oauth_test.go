package connector

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubAuthorizationUsesFixedEndpointsAndScope(t *testing.T) {
	o := NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	raw, err := o.StartPreconfigured(t.Context(), "tg:1", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path == "" || !strings.HasPrefix(u.Path, "/oauth/github/start/") {
		t.Fatalf("GitHub start URL = %s", u)
	}
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	providerURL, binding, _, _, ok := o.StartAuthorization(state)
	if !ok || binding == "" {
		t.Fatal("GitHub start state was not available for the binding page")
	}
	u, err = url.Parse(providerURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "github.com" || u.Path != "/login/oauth/authorize" {
		t.Fatalf("GitHub authorize URL = %s", u)
	}
	if got := u.Query().Get("scope"); got != "repo read:org" {
		t.Fatalf("scope = %q", got)
	}
	if got := u.Query().Get("resource"); got != "" {
		t.Fatalf("GitHub authorization must not include resource: %q", got)
	}
	for _, pending := range o.pending {
		if pending.TokenEndpoint != githubTokenEndpointURL {
			t.Fatalf("token endpoint = %q", pending.TokenEndpoint)
		}
	}
}

func TestGitHubOAuthTokenErrorsAreActionable(t *testing.T) {
	for code, want := range map[string]string{
		"incorrect_client_credentials": "Client ID или secret",
		"redirect_uri_mismatch":        "https://ziz.example/oauth/github/callback",
		"bad_verification_code":        "истёк",
	} {
		if got := oauthTokenError(code, "https://ziz.example/oauth/github/callback", true); !strings.Contains(got.Error(), want) {
			t.Errorf("%s: %v", code, got)
		}
	}
	if !githubTokenEndpoint(githubTokenEndpointURL) || githubTokenEndpoint("https://evil.example/token") {
		t.Fatal("GitHub token endpoint trust check is wrong")
	}
}

func TestRefreshRotatesStoredOAuthTokens(t *testing.T) {
	s, err := Open(t.TempDir(), key())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	s.rows = append(s.rows, Connector{
		Owner: "tg:1", Name: "notion", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "access-1", RefreshToken: "refresh-1",
		ExpiresAt: now.Add(30 * time.Second), OAuthTokenEndpoint: "https://1.1.1.1/token", OAuthClientID: "client",
	})
	o := NewOAuth(s, func(path string) string { return "https://ziz.example" + path })
	o.now = func() time.Time { return now }
	o.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.String(); got != "https://1.1.1.1/token" {
			t.Fatalf("token endpoint = %s", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(body, []byte("grant_type=refresh_token")) || !bytes.Contains(body, []byte("refresh_token=refresh-1")) {
			t.Fatalf("refresh request = %s", body)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"access_token":"access-2","refresh_token":"refresh-2","expires_in":3600}`))}, nil
	})}
	updated, err := o.Refresh(context.Background(), s.rows[0], false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Token != "access-2" || updated.RefreshToken != "refresh-2" || !updated.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("updated token = %+v", updated)
	}
	stored, err := s.Get("tg:1", "notion")
	if err != nil || stored.Token != "access-2" || stored.RefreshToken != "refresh-2" {
		t.Fatalf("stored token = %+v, %v", stored, err)
	}
}

func TestRefreshFailureAsksForReconnect(t *testing.T) {
	s, err := Open(t.TempDir(), key())
	if err != nil {
		t.Fatal(err)
	}
	x := Connector{Owner: "tg:1", Name: "notion", Auth: "oauth", Token: "access"}
	s.rows = append(s.rows, x)
	o := NewOAuth(s, func(path string) string { return "https://ziz.example" + path })
	if _, err := o.Refresh(context.Background(), x, true); err == nil || !strings.Contains(err.Error(), "подключить сервис заново") {
		t.Fatalf("refresh failure = %v", err)
	}
}

func TestPendingOAuthPurgesExpiredStatesAndLimitsOwner(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	o := NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	o.now = func() time.Time { return now }
	o.pending["expired"] = pendingOAuth{Owner: "tg:1", Created: now.Add(-pendingOAuthTTL)}
	if err := o.rememberPending("fresh", pendingOAuth{Owner: "tg:1", Created: now}); err != nil {
		t.Fatal(err)
	}
	if _, ok := o.pending["expired"]; ok {
		t.Fatal("expired OAuth state was retained")
	}
	for _, state := range []string{"state-1", "state-2"} {
		if err := o.rememberPending(state, pendingOAuth{Owner: "tg:1", Created: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.rememberPending("too-many", pendingOAuth{Owner: "tg:1", Created: now}); err == nil {
		t.Fatal("OAuth pending owner limit was not enforced")
	}
	if err := o.rememberPending("other-owner", pendingOAuth{Owner: "tg:2", Created: now}); err != nil {
		t.Fatalf("limit should be per owner: %v", err)
	}
}

func TestCallbackRejectsWrongBindingWithoutConsumingState(t *testing.T) {
	o := NewOAuth(nil, func(path string) string { return "https://example.com" + path })
	o.pending["state"] = pendingOAuth{Created: time.Now(), Binding: "right", Started: true, TokenEndpoint: ":invalid"}
	if _, err := o.Callback(context.Background(), "code", "state", "wrong"); err == nil {
		t.Fatal("wrong binding accepted")
	}
	if _, ok := o.pending["state"]; !ok {
		t.Fatal("wrong binding consumed state")
	}
	_, _ = o.Callback(context.Background(), "code", "state", "right")
	if _, ok := o.pending["state"]; ok {
		t.Fatal("valid binding did not consume state")
	}
}
