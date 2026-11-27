// Package connector holds Ziz's personal MCP connectors (задача 26):
// per-owner, per-name credentials (bearer token or OAuth) to call a remote
// MCP server on someone's behalf.
package connector

// Minimal MCP OAuth 2.1 authorization-code + PKCE client flow: start a
// login, land the callback, refresh tokens. Endpoint discovery and dynamic
// client registration live in oauth_discovery.go.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/netguard"
)

type pendingOAuth struct {
	Owner, Name, Resource, Verifier, ClientID, TokenEndpoint string
	ClientSecret, RevocationEndpoint                         string
	Created                                                  time.Time
	AuthorizationURL, Binding                                string
	Started                                                  bool
}

const (
	githubAuthorizeEndpoint = "https://github.com/login/oauth/authorize"
	githubTokenEndpointURL  = "https://github.com/login/oauth/access_token"
	// repo is required by GitHub Remote MCP for private repositories. read:org
	// lets it resolve organization repositories without granting org writes.
	githubScope        = "repo read:org"
	pendingOAuthTTL    = 10 * time.Minute
	maxPendingPerOwner = 3
)

// StartPreconfigured starts GitHub's documented OAuth App flow. These
// endpoints must not be discovered from an MCP server: a discovered token URL
// could otherwise receive this server's configured client secret.
func (o *OAuth) StartPreconfigured(ctx context.Context, owner, name, resource, clientID, clientSecret string) (string, error) {
	if clientID == "" || clientSecret == "" {
		return "", errors.New("GitHub OAuth is not configured on the server")
	}
	if err := SafeURL(ctx, resource); err != nil {
		return "", err
	}
	verifier, err := randText(32)
	if err != nil {
		return "", err
	}
	state, err := randText(24)
	if err != nil {
		return "", err
	}
	binding, err := randText(24)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {o.PublicURL("/oauth/github/callback")}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "scope": {githubScope}}
	authorizationURL := githubAuthorizeEndpoint + "?" + q.Encode()
	if err := o.rememberPending(state, pendingOAuth{Owner: owner, Name: name, Resource: resource, Verifier: verifier, ClientID: clientID, ClientSecret: clientSecret, TokenEndpoint: githubTokenEndpointURL, Created: o.currentTime(), AuthorizationURL: authorizationURL, Binding: binding}); err != nil {
		return "", err
	}
	return o.PublicURL("/oauth/github/start/" + state), nil
}

type OAuth struct {
	Store     *Store
	PublicURL func(string) string
	HTTP      *http.Client
	mu        sync.Mutex
	pending   map[string]pendingOAuth
	now       func() time.Time

	refreshMu          sync.Mutex
	githubClientID     string
	githubClientSecret string
}

func NewOAuth(s *Store, public func(string) string) *OAuth {
	return &OAuth{Store: s, PublicURL: public, HTTP: netguard.NewHTTPClient(15 * time.Second), pending: map[string]pendingOAuth{}, now: time.Now}
}

// SetGitHubClient provides the process-local OAuth App credentials required
// for GitHub refreshes. They are never written to a person's connector file.
func (o *OAuth) SetGitHubClient(clientID, clientSecret string) {
	o.githubClientID, o.githubClientSecret = clientID, clientSecret
}

func (o *OAuth) Start(ctx context.Context, owner, name, resource string) (string, error) {
	if o.Store == nil || o.PublicURL == nil {
		return "", errors.New("oauth connector is not configured")
	}
	if e := SafeURL(ctx, resource); e != nil {
		return "", e
	}
	protected, e := o.protectedMeta(ctx, resource)
	if e != nil {
		return "", e
	}
	if len(protected.AuthorizationServers) == 0 {
		return "", errors.New("MCP server did not publish an authorization server")
	}
	authBase := strings.TrimRight(protected.AuthorizationServers[0], "/")
	if e := SafeURL(ctx, authBase); e != nil {
		return "", e
	}
	meta, e := o.authorizationMeta(ctx, authBase)
	if e != nil {
		return "", e
	}
	if meta.AuthorizationEndpoint == "" || meta.TokenEndpoint == "" {
		return "", errors.New("authorization server metadata is incomplete")
	}
	if err := validateOAuthEndpoints(ctx, meta); err != nil {
		return "", err
	}
	clientID, e := o.register(ctx, meta.RegistrationEndpoint)
	if e != nil {
		return "", e
	}
	verifier, e := randText(32)
	if e != nil {
		return "", e
	}
	state, e := randText(24)
	if e != nil {
		return "", e
	}
	binding, e := randText(24)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {o.PublicURL("/oauth/mcp/callback")}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "resource": {resource}}
	authorizationURL := meta.AuthorizationEndpoint + "?" + q.Encode()
	if err := o.rememberPending(state, pendingOAuth{Owner: owner, Name: name, Resource: resource, Verifier: verifier, ClientID: clientID, TokenEndpoint: meta.TokenEndpoint, RevocationEndpoint: meta.RevocationEndpoint, Created: o.currentTime(), AuthorizationURL: authorizationURL, Binding: binding}); err != nil {
		return "", err
	}
	return o.PublicURL("/oauth/mcp/start/" + state), nil
}

// StartAuthorization returns the provider URL and opaque binding for a short
// Ziz-hosted start page. The binding is put in an HttpOnly cookie by the web
// handler and must return with the provider callback.
func (o *OAuth) StartAuthorization(state string) (authorizationURL, binding, owner, name string, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgePendingLocked(o.currentTime())
	pending, ok := o.pending[state]
	if !ok || pending.Started || pending.AuthorizationURL == "" || pending.Binding == "" {
		return "", "", "", "", false
	}
	return pending.AuthorizationURL, pending.Binding, pending.Owner, pending.Name, true
}

// BeginAuthorization atomically spends the start link while retaining the callback state.
func (o *OAuth) BeginAuthorization(state string) (authorizationURL, binding string, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgePendingLocked(o.currentTime())
	p, ok := o.pending[state]
	if !ok || p.Started || p.AuthorizationURL == "" || p.Binding == "" {
		return "", "", false
	}
	p.Started = true
	o.pending[state] = p
	return p.AuthorizationURL, p.Binding, true
}

func (o *OAuth) Callback(ctx context.Context, code, state, binding string) (Connector, error) {
	o.mu.Lock()
	o.purgePendingLocked(o.currentTime())
	p, ok := o.pending[state]
	if !ok || !p.Started || !sameBinding(p.Binding, binding) {
		o.mu.Unlock()
		return Connector{}, errors.New("oauth link expired")
	}
	delete(o.pending, state)
	o.mu.Unlock()
	v := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {o.PublicURL("/oauth/mcp/callback")}, "client_id": {p.ClientID}, "code_verifier": {p.Verifier}}
	if p.ClientSecret != "" {
		if !githubTokenEndpoint(p.TokenEndpoint) {
			return Connector{}, errors.New("configured client secret may only be sent to GitHub's token endpoint")
		}
		v.Set("client_secret", p.ClientSecret)
		v.Set("redirect_uri", o.PublicURL("/oauth/github/callback"))
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenEndpoint, strings.NewReader(v.Encode()))
	if e != nil {
		return Connector{}, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if e = SafeURL(ctx, p.TokenEndpoint); e != nil {
		return Connector{}, e
	}
	res, e := netguard.NoRedirect(o.httpClient()).Do(req)
	if e != nil {
		return Connector{}, e
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && p.ClientSecret != "" {
		return Connector{}, errors.New("GitHub OAuth вернул 404: Client ID, вероятно, от GitHub App; создай OAuth App и проверь Client ID")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return Connector{}, fmt.Errorf("oauth token endpoint: HTTP %d", res.StatusCode)
	}
	var token oauthToken
	if e = json.NewDecoder(res.Body).Decode(&token); e != nil {
		return Connector{}, e
	}
	if token.Error != "" {
		return Connector{}, oauthTokenError(token.Error, o.PublicURL("/oauth/github/callback"), p.ClientSecret != "")
	}
	if token.AccessToken == "" {
		return Connector{}, errors.New("oauth token response has no access_token")
	}
	_, tools, e := mcp.Connect(ctx, p.Name, p.Resource, token.AccessToken)
	if e != nil {
		return Connector{}, e
	}
	return o.Store.Add(ctx, Connector{
		Owner: p.Owner, Name: p.Name, URL: p.Resource, Auth: "oauth", Token: token.AccessToken,
		RefreshToken: token.RefreshToken, ExpiresAt: tokenExpiry(o.currentTime(), token.ExpiresIn),
		OAuthTokenEndpoint: p.TokenEndpoint, OAuthRevocationEndpoint: p.RevocationEndpoint, OAuthClientID: p.ClientID, OAuthGitHub: p.ClientSecret != "",
		Tools: tools,
	})
}

func sameBinding(want, got string) bool {
	if want == "" || got == "" || len(want) != len(got) {
		return false
	}
	var diff byte
	for i := range want {
		diff |= want[i] ^ got[i]
	}
	return diff == 0
}

func (o *OAuth) rememberPending(state string, pending pendingOAuth) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgePendingLocked(o.currentTime())
	count := 0
	for _, existing := range o.pending {
		if existing.Owner == pending.Owner {
			count++
		}
	}
	if count >= maxPendingPerOwner {
		return errors.New("слишком много незавершённых OAuth-подключений; закончи один из входов или подожди 10 минут")
	}
	o.pending[state] = pending
	return nil
}

func (o *OAuth) purgePendingLocked(now time.Time) {
	for state, pending := range o.pending {
		if !now.Before(pending.Created.Add(pendingOAuthTTL)) {
			delete(o.pending, state)
		}
	}
}

const refreshAhead = time.Minute

// Refresh rotates an OAuth token just before it expires, or after a failed
// request when force is true. Calls are serialized so refresh-token rotation
// cannot race itself.
func (o *OAuth) Refresh(ctx context.Context, x Connector, force bool) (Connector, error) {
	if x.Auth != "oauth" || (!force && !needsRefresh(o.currentTime(), x.ExpiresAt)) {
		return x, nil
	}
	if o.Store == nil {
		return Connector{}, errors.New("OAuth connector storage is not configured")
	}
	o.refreshMu.Lock()
	defer o.refreshMu.Unlock()

	current, err := o.Store.Get(x.Owner, x.Name)
	if err != nil {
		return Connector{}, err
	}
	if current.Token != x.Token || (!force && !needsRefresh(o.currentTime(), current.ExpiresAt)) {
		return current, nil // another request already refreshed it
	}
	if current.RefreshToken == "" || current.OAuthTokenEndpoint == "" || current.OAuthClientID == "" {
		return Connector{}, reconnectError(current.Name)
	}

	values := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {current.RefreshToken}, "client_id": {current.OAuthClientID}}
	if current.OAuthGitHub {
		if o.githubClientID != current.OAuthClientID || o.githubClientSecret == "" {
			return Connector{}, reconnectError(current.Name)
		}
		values.Set("client_secret", o.githubClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, current.OAuthTokenEndpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return Connector{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if err = SafeURL(ctx, current.OAuthTokenEndpoint); err != nil {
		return Connector{}, err
	}
	res, err := netguard.NoRedirect(o.httpClient()).Do(req)
	if err != nil {
		return Connector{}, reconnectError(current.Name)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return Connector{}, reconnectError(current.Name)
	}
	var token oauthToken
	if err = json.NewDecoder(res.Body).Decode(&token); err != nil || token.Error != "" || token.AccessToken == "" {
		return Connector{}, reconnectError(current.Name)
	}
	updated, err := o.Store.UpdateOAuthTokens(current.Owner, current.Name, token.AccessToken, token.RefreshToken, tokenExpiry(o.currentTime(), token.ExpiresIn))
	if err != nil {
		return Connector{}, err
	}
	return updated, nil
}

func (o *OAuth) currentTime() time.Time {
	if o.now != nil {
		return o.now()
	}
	return time.Now()
}

func needsRefresh(now, expiresAt time.Time) bool {
	return !expiresAt.IsZero() && !now.Before(expiresAt.Add(-refreshAhead))
}

func tokenExpiry(now time.Time, seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(seconds) * time.Second)
}

func reconnectError(name string) error {
	return fmt.Errorf("OAuth-доступ к %s истёк или был отозван; предложи человеку подключить сервис заново", name)
}

func (o *OAuth) httpClient() *http.Client {
	if o.HTTP == nil {
		return netguard.NewHTTPClient(15 * time.Second)
	}
	return o.HTTP
}

func githubTokenEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.String() == githubTokenEndpointURL
}

type oauthToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

func oauthTokenError(code, redirectURL string, github bool) error {
	if github {
		switch code {
		case "incorrect_client_credentials":
			return errors.New("GitHub отклонил Client ID или secret: проверь OAuth App")
		case "redirect_uri_mismatch":
			return fmt.Errorf("GitHub OAuth callback не совпадает: в OAuth App укажи %s", redirectURL)
		case "bad_verification_code":
			return errors.New("GitHub OAuth code уже использован или истёк; начни подключение заново")
		}
	}
	return fmt.Errorf("oauth token error: %s", code)
}

func randText(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
