package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/connector"
)

func TestConnectorOAuthStartBindsBrowserSession(t *testing.T) {
	oauth := connector.NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	start, err := oauth.StartPreconfigured(context.Background(), "tg:123456", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(start)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) { a.handleConnectorOAuthStart(w, r, oauth, "github") })
	mux.HandleFunc("POST /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) { a.handleConnectorOAuthStart(w, r, oauth, "github") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	page, err := client.Get(srv.URL + u.Path)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, page)
	if page.StatusCode != http.StatusOK || !strings.Contains(body, "tg:••••") || !strings.Contains(body, "scope <code>repo</code>") || !strings.Contains(body, "OAuth App") || strings.Contains(body, "tg:123456") || len(page.Cookies()) != 0 {
		t.Fatalf("start page status=%d body=%q cookies=%v", page.StatusCode, body, page.Cookies())
	}
	_ = page.Body.Close()

	post, err := client.Post(srv.URL+u.Path, "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer post.Body.Close()
	if post.StatusCode != http.StatusFound || !strings.HasPrefix(post.Header.Get("Location"), "https://github.com/login/oauth/authorize?") {
		t.Fatalf("continue response = %d %q", post.StatusCode, post.Header.Get("Location"))
	}
	cookies := post.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "ziz_oauth_github" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("binding cookie = %+v", cookies)
	}
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if _, err := oauth.Callback(context.Background(), "code", state, ""); err == nil {
		t.Fatal("callback without the binding cookie was accepted")
	}
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
