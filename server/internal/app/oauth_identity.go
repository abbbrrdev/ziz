package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const googleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
const githubUserInfoURL = "https://api.github.com/user"

// oauthAccount queries only fixed provider endpoints. It never logs a token or
// provider response, follows no redirects and bounds both time and body size.
func oauthAccount(ctx context.Context, endpoint, token string, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", errors.New("identity request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("identity unavailable")
	}
	var result struct {
		Email    string `json:"email"`
		Login    string `json:"login"`
		Verified bool   `json:"email_verified"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result) != nil {
		return "", errors.New("identity unavailable")
	}
	if result.Login != "" {
		return strings.TrimSpace(result.Login), nil
	}
	if result.Verified && result.Email != "" {
		return strings.TrimSpace(result.Email), nil
	}
	return "", errors.New("identity unavailable")
}

func (a *app) connectedAccount(ctx context.Context, owner, provider, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var token, endpoint string
	switch provider {
	case "google":
		endpoint = googleUserInfoURL
		token, _ = a.google.Token(ctx, owner)
	case "github":
		endpoint = githubUserInfoURL
		if c, err := a.connectors.Get(owner, name); err == nil {
			token = c.Token
		}
	}
	if token == "" {
		return ""
	}
	client := a.oauthIdentityClient
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	account, _ := oauthAccount(ctx, endpoint, token, client)
	return account
}
