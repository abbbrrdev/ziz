package connector

// Minimal MCP OAuth 2.1 authorization-code + PKCE client. Endpoints are
// discovered from the protected resource and authorization server metadata.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/netguard"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type oauthMeta struct {
	AuthorizationServers  []string `json:"authorization_servers"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
}
type pendingOAuth struct {
	Owner, Name, Resource, Verifier, ClientID, TokenEndpoint string
	ClientSecret                                             string
	Created                                                  time.Time
	AuthorizationURL, Binding                                string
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
	if err := o.rememberPending(state, pendingOAuth{Owner: owner, Name: name, Resource: resource, Verifier: verifier, ClientID: clientID, TokenEndpoint: meta.TokenEndpoint, Created: o.currentTime(), AuthorizationURL: authorizationURL, Binding: binding}); err != nil {
		return "", err
	}
	return o.PublicURL("/oauth/mcp/start/" + state), nil
}

// protectedMeta follows the MCP authorization challenge. Servers such as
// Notion deliberately answer an unauthenticated MCP request with 401 and a
// resource_metadata URL; that is discovery, not a failed login.
func (o *OAuth) protectedMeta(ctx context.Context, resource string) (oauthMeta, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resource, nil)
	if err != nil {
		return oauthMeta{}, err
	}
	res, err := o.httpClient().Do(req)
	if err != nil {
		return oauthMeta{}, err
	}
	metaURL := resourceMetadataURL(res.Header.Get("WWW-Authenticate"))
	res.Body.Close()
	if metaURL != "" {
		return o.metaURL(ctx, metaURL)
	}
	// RFC 9728 fallback: metadata is rooted at the origin, not appended to
	// the MCP path (the old code incorrectly requested /mcp/.well-known/...).
	u, err := url.Parse(resource)
	if err != nil {
		return oauthMeta{}, err
	}
	return o.metaURL(ctx, u.Scheme+"://"+u.Host+"/.well-known/oauth-protected-resource")
}

func resourceMetadataURL(header string) string {
	const key = "resource_metadata=\""
	i := strings.Index(header, key)
	if i < 0 {
		return ""
	}
	rest := header[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func (o *OAuth) metaURL(ctx context.Context, raw string) (oauthMeta, error) {
	if err := SafeURL(ctx, raw); err != nil {
		return oauthMeta{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return oauthMeta{}, err
	}
	res, err := o.httpClient().Do(req)
	if err != nil {
		return oauthMeta{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return oauthMeta{}, fmt.Errorf("oauth discovery: HTTP %d", res.StatusCode)
	}
	var m oauthMeta
	err = json.NewDecoder(res.Body).Decode(&m)
	return m, err
}

// authorizationMeta uses RFC 8414 path insertion. For example, GitHub
// advertises https://github.com/login/oauth, whose metadata is at
// https://github.com/.well-known/oauth-authorization-server/login/oauth —
// not under /login/oauth/.well-known/.
func (o *OAuth) authorizationMeta(ctx context.Context, issuer string) (oauthMeta, error) {
	raw, err := authorizationMetadataURL(issuer)
	if err != nil {
		return oauthMeta{}, err
	}
	return o.metaURL(ctx, raw)
}

func authorizationMetadataURL(issuer string) (string, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("invalid OAuth authorization server URL")
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = "/.well-known/oauth-authorization-server" + strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// StartAuthorization returns the provider URL and opaque binding for a short
// Ziz-hosted start page. The binding is put in an HttpOnly cookie by the web
// handler and must return with the provider callback.
func (o *OAuth) StartAuthorization(state string) (authorizationURL, binding, owner, name string, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgePendingLocked(o.currentTime())
	pending, ok := o.pending[state]
	if !ok || pending.AuthorizationURL == "" || pending.Binding == "" {
		return "", "", "", "", false
	}
	return pending.AuthorizationURL, pending.Binding, pending.Owner, pending.Name, true
}

func (o *OAuth) Callback(ctx context.Context, code, state, binding string) (Connector, error) {
	o.mu.Lock()
	o.purgePendingLocked(o.currentTime())
	p, ok := o.pending[state]
	delete(o.pending, state)
	o.mu.Unlock()
	if !ok || !sameBinding(p.Binding, binding) {
		return Connector{}, errors.New("oauth link expired")
	}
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
	cli, tools, e := mcp.Connect(ctx, p.Name, p.Resource, token.AccessToken)
	if e != nil {
		return Connector{}, e
	}
	_ = cli
	return o.Store.Add(ctx, Connector{
		Owner: p.Owner, Name: p.Name, URL: p.Resource, Auth: "oauth", Token: token.AccessToken,
		RefreshToken: token.RefreshToken, ExpiresAt: tokenExpiry(o.currentTime(), token.ExpiresIn),
		OAuthTokenEndpoint: p.TokenEndpoint, OAuthClientID: p.ClientID, OAuthGitHub: p.ClientSecret != "",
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
func (o *OAuth) meta(ctx context.Context, base, path string) (oauthMeta, error) {
	u := strings.TrimRight(base, "/") + path
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if e != nil {
		return oauthMeta{}, e
	}
	res, e := o.httpClient().Do(req)
	if e != nil {
		return oauthMeta{}, e
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return oauthMeta{}, fmt.Errorf("oauth discovery: HTTP %d", res.StatusCode)
	}
	var m oauthMeta
	e = json.NewDecoder(res.Body).Decode(&m)
	return m, e
}
func (o *OAuth) register(ctx context.Context, endpoint string) (string, error) {
	if endpoint == "" {
		return "", errors.New("authorization server does not support dynamic client registration")
	}
	if err := SafeURL(ctx, endpoint); err != nil {
		return "", err
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(fmt.Sprintf(`{"client_name":"Ziz","redirect_uris":[%q],"grant_types":["authorization_code","refresh_token"],"token_endpoint_auth_method":"none"}`, o.PublicURL("/oauth/mcp/callback"))))
	if e != nil {
		return "", e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := o.httpClient().Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	var out struct {
		ClientID string `json:"client_id"`
	}
	if e = json.NewDecoder(res.Body).Decode(&out); e != nil {
		return "", e
	}
	if out.ClientID == "" {
		return "", errors.New("dynamic registration returned no client_id")
	}
	return out.ClientID, nil
}

func (o *OAuth) httpClient() *http.Client {
	if o.HTTP == nil {
		return netguard.NewHTTPClient(15 * time.Second)
	}
	return o.HTTP
}

func validateOAuthEndpoints(ctx context.Context, meta oauthMeta) error {
	for _, endpoint := range []string{meta.AuthorizationEndpoint, meta.TokenEndpoint, meta.RegistrationEndpoint} {
		if endpoint == "" {
			continue
		}
		if err := SafeURL(ctx, endpoint); err != nil {
			return fmt.Errorf("unsafe OAuth endpoint: %w", err)
		}
	}
	return nil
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
