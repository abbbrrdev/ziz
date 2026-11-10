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
	Created                                                  time.Time
}
type OAuth struct {
	Store     *Store
	PublicURL func(string) string
	HTTP      *http.Client
	mu        sync.Mutex
	pending   map[string]pendingOAuth
}

func NewOAuth(s *Store, public func(string) string) *OAuth {
	return &OAuth{Store: s, PublicURL: public, HTTP: &http.Client{Timeout: 15 * time.Second}, pending: map[string]pendingOAuth{}}
}
func (o *OAuth) Start(ctx context.Context, owner, name, resource string) (string, error) {
	if o.Store == nil || o.PublicURL == nil {
		return "", errors.New("oauth connector is not configured")
	}
	if e := SafeURL(ctx, resource); e != nil {
		return "", e
	}
	protected, e := o.meta(ctx, resource, "/.well-known/oauth-protected-resource")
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
	meta, e := o.meta(ctx, authBase, "/.well-known/oauth-authorization-server")
	if e != nil {
		return "", e
	}
	if meta.AuthorizationEndpoint == "" || meta.TokenEndpoint == "" {
		return "", errors.New("authorization server metadata is incomplete")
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
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {o.PublicURL("/oauth/mcp/callback")}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "resource": {resource}}
	o.mu.Lock()
	o.pending[state] = pendingOAuth{Owner: owner, Name: name, Resource: resource, Verifier: verifier, ClientID: clientID, TokenEndpoint: meta.TokenEndpoint, Created: time.Now()}
	o.mu.Unlock()
	return meta.AuthorizationEndpoint + "?" + q.Encode(), nil
}
func (o *OAuth) Callback(ctx context.Context, code, state string) (Connector, error) {
	o.mu.Lock()
	p, ok := o.pending[state]
	delete(o.pending, state)
	o.mu.Unlock()
	if !ok || time.Since(p.Created) > 10*time.Minute {
		return Connector{}, errors.New("oauth link expired")
	}
	v := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {o.PublicURL("/oauth/mcp/callback")}, "client_id": {p.ClientID}, "code_verifier": {p.Verifier}}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenEndpoint, strings.NewReader(v.Encode()))
	if e != nil {
		return Connector{}, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := o.HTTP.Do(req)
	if e != nil {
		return Connector{}, e
	}
	defer res.Body.Close()
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if e = json.NewDecoder(res.Body).Decode(&token); e != nil {
		return Connector{}, e
	}
	if token.AccessToken == "" {
		return Connector{}, errors.New("oauth token response has no access_token")
	}
	cli, tools, e := mcp.Connect(ctx, p.Name, p.Resource, token.AccessToken)
	if e != nil {
		return Connector{}, e
	}
	_ = cli
	return o.Store.Add(ctx, Connector{Owner: p.Owner, Name: p.Name, URL: p.Resource, Auth: "oauth", Token: token.AccessToken, Tools: tools})
}
func (o *OAuth) meta(ctx context.Context, base, path string) (oauthMeta, error) {
	u := strings.TrimRight(base, "/") + path
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if e != nil {
		return oauthMeta{}, e
	}
	res, e := o.HTTP.Do(req)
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
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(fmt.Sprintf(`{"client_name":"Ziz","redirect_uris":[%q],"grant_types":["authorization_code","refresh_token"],"token_endpoint_auth_method":"none"}`, o.PublicURL("/oauth/mcp/callback"))))
	if e != nil {
		return "", e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := o.HTTP.Do(req)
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
func randText(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
