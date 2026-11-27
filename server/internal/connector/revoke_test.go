package connector

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHubRevokeFailureRetryAndStale(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, key())
	if err != nil {
		t.Fatal(err)
	}
	x, err := s.Add(context.Background(), Connector{Owner: "tg:1", Name: "github", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "access", OAuthGitHub: true, OAuthClientID: "client"})
	if err != nil {
		t.Fatal(err)
	}
	o := NewOAuth(s, func(p string) string { return p })
	o.SetGitHubClient("client", "secret")
	status, calls := http.StatusServiceUnavailable, 0
	o.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		user, pass, ok := r.BasicAuth()
		body, _ := io.ReadAll(r.Body)
		if !ok || user != "client" || pass != "secret" || r.Method != http.MethodDelete || r.URL.String() != "https://api.github.com/applications/client/grant" || !strings.Contains(string(body), `"access_token":"access"`) {
			t.Error("invalid GitHub revoke request")
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := o.RevokeGeneration(context.Background(), x.Owner, x.Name, "old"); !errors.Is(err, ErrStaleGeneration) || calls != 0 {
		t.Fatalf("stale: %v %d", err, calls)
	}
	if err := o.RevokeGeneration(context.Background(), x.Owner, x.Name, x.Generation); !errors.Is(err, ErrRevocationFailed) {
		t.Fatalf("failed revoke: %v", err)
	}
	if _, err := s.Get(x.Owner, x.Name); !errors.Is(err, ErrRevocationPending) {
		t.Fatalf("local access: %v", err)
	}
	reopened, err := Open(dir, key())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Get(x.Owner, x.Name); !errors.Is(err, ErrRevocationPending) {
		t.Fatal("disabled status did not survive restart")
	}
	if g, err := reopened.Generation(x.Owner, x.Name); err != nil || g != x.Generation {
		t.Fatal("retry generation did not survive restart")
	}
	if _, err := s.UpdateOAuthTokens(x.Owner, x.Name, "new", "", x.ExpiresAt); !errors.Is(err, ErrRevocationPending) {
		t.Fatalf("refresh: %v", err)
	}
	status = http.StatusNoContent
	if err := o.RevokeGeneration(context.Background(), x.Owner, x.Name, x.Generation); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("requests = %d", calls)
	}
	if _, err := s.Get(x.Owner, x.Name); err == nil {
		t.Fatal("connector retained")
	}
}

func TestGenericRevokeBothTokensAndMissingEndpoint(t *testing.T) {
	s, _ := Open(t.TempDir(), key())
	x, err := s.Add(context.Background(), Connector{Owner: "tg:1", Name: "notion", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "access", RefreshToken: "refresh", OAuthClientID: "client"})
	if err != nil {
		t.Fatal(err)
	}
	o := NewOAuth(s, func(p string) string { return p })
	if err := o.RevokeGeneration(context.Background(), x.Owner, x.Name, x.Generation); !errors.Is(err, ErrRevocationUnsupported) {
		t.Fatalf("unsupported: %v", err)
	}
	s.mu.Lock()
	s.rows[0].OAuthRevocationEndpoint = "https://1.1.1.1/revoke"
	s.mu.Unlock()
	seen := map[string]bool{}
	o.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.URL.String() != "https://1.1.1.1/revoke" || r.Form.Get("client_id") != "client" {
			t.Error("invalid request")
		}
		seen[r.Form.Get("token")] = true
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := o.RevokeGeneration(context.Background(), x.Owner, x.Name, x.Generation); err != nil {
		t.Fatal(err)
	}
	if !seen["access"] || !seen["refresh"] {
		t.Fatal("both tokens must be revoked")
	}
}

func TestAddSaveFailureDoesNotActivateConnector(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(t.TempDir(), "missing", "connectors.json")
	_, err = s.Add(context.Background(), Connector{Owner: "tg:1", Name: "test", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "access"})
	if err == nil {
		t.Fatal("expected save failure")
	}
	if len(s.List("tg:1")) != 0 {
		t.Fatal("failed save left an active connector")
	}
}
