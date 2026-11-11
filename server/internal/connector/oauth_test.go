package connector

import (
	"net/url"
	"strings"
	"testing"
)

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
