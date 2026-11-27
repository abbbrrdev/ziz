package connector

// OAuth endpoint discovery (RFC 8414/9728 metadata, protected-resource
// challenge) and dynamic client registration (RFC 7591) — the parts of
// oauth.go's Start() that figure out *where* to send the person before any
// token exchange happens (oauth.go) takes over.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type oauthMeta struct {
	AuthorizationServers  []string `json:"authorization_servers"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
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

func validateOAuthEndpoints(ctx context.Context, meta oauthMeta) error {
	for _, endpoint := range []string{meta.AuthorizationEndpoint, meta.TokenEndpoint, meta.RegistrationEndpoint, meta.RevocationEndpoint} {
		if endpoint == "" {
			continue
		}
		if err := SafeURL(ctx, endpoint); err != nil {
			return fmt.Errorf("unsafe OAuth endpoint: %w", err)
		}
	}
	return nil
}
