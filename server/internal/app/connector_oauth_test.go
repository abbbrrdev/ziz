package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/web"
)

func newConnectorTestServer(t *testing.T, oauth *connector.OAuth, provider string) (*httptest.Server, *http.Client) {
	t.Helper()
	a := &app{web: web.New("https://ziz.example", slog.New(slog.NewTextHandler(io.Discard, nil)))}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/"+provider+"/start/{state}", func(w http.ResponseWriter, r *http.Request) {
		a.handleConnectorOAuthStart(w, r, oauth, provider)
	})
	mux.HandleFunc("POST /oauth/"+provider+"/go/{state}", func(w http.ResponseWriter, r *http.Request) {
		a.handleConnectorOAuthGo(w, r, oauth, provider)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return srv, client
}

// Preview fetches do not spend the link; a POST does.
func TestConnectorOAuthStartIsAnOGPreviewThatNeverSpendsState(t *testing.T) {
	oauth := connector.NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	start, err := oauth.StartPreconfigured(context.Background(), "tg:123456", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(start)
	if err != nil {
		t.Fatal(err)
	}
	srv, client := newConnectorTestServer(t, oauth, "github")

	for i := 0; i < 2; i++ {
		page, err := client.Get(srv.URL + u.Path)
		if err != nil {
			t.Fatal(err)
		}
		body := readAll(t, page)
		if page.StatusCode != http.StatusOK ||
			!strings.Contains(body, `<meta property="og:title" content="Подключить GitHub к Ziz">`) ||
			!strings.Contains(body, `<meta property="og:image" content="https://ziz.example/og/github.png">`) ||
			!strings.Contains(body, `<meta property="og:image:width" content="1200">`) ||
			!strings.Contains(body, `<meta name="twitter:card" content="summary_large_image">`) ||
			!strings.Contains(body, "tg:••••") ||
			strings.Contains(body, "tg:123456") ||
			!strings.Contains(body, "/oauth/github/go/") ||
			len(page.Cookies()) != 0 {
			t.Fatalf("preview GET %d: status=%d cookies=%v body=%q", i, page.StatusCode, page.Cookies(), body)
		}
		_ = page.Body.Close()
	}

	// The preview fetcher's repeated GETs above must not have spent
	// anything: the real continuation (GET .../go) still works.
	goResp, err := client.Post(srv.URL+"/oauth/github/go/"+stateFromStart(t, start), "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer goResp.Body.Close()
	if goResp.StatusCode != http.StatusFound || !strings.HasPrefix(goResp.Header.Get("Location"), "https://github.com/login/oauth/authorize?") {
		t.Fatalf("go response = %d %q", goResp.StatusCode, goResp.Header.Get("Location"))
	}
	cookies := goResp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != oauthBindingCookieName("github", stateFromStart(t, start)) || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("binding cookie = %+v", cookies)
	}

	if _, err := oauth.Callback(context.Background(), "code", stateFromStart(t, start), ""); err == nil {
		t.Fatal("callback without the binding cookie was accepted")
	}
}

// TestConnectorOAuthGoTwiceStillResolves: visiting .../go itself more than
// once (e.g. the person double-taps the button, reloads, or a prefetcher
// follows it) must not spend the pending auth either — only Callback does.
// StartAuthorization still resolving is the same check Callback itself
// relies on; a real token exchange needs a live GitHub token endpoint this
// test has no business mocking.
func TestConnectorOAuthGoIsOneTime(t *testing.T) {
	oauth := connector.NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	start, err := oauth.StartPreconfigured(context.Background(), "tg:1", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	srv, client := newConnectorTestServer(t, oauth, "github")
	state := stateFromStart(t, start)
	for i, want := range []int{http.StatusFound, http.StatusNotFound} {
		resp, err := client.Post(srv.URL+"/oauth/github/go/"+state, "application/x-www-form-urlencoded", nil)
		if err != nil {
			t.Fatal(err)
		}
		body := readAll(t, resp)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("go %d: status %d, want %d", i, resp.StatusCode, want)
		}
		if i == 1 && !strings.Contains(body, "Ссылка устарела") {
			t.Fatalf("expired page: %s", body)
		}
	}
	page, err := client.Get(srv.URL + "/oauth/github/start/" + state)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusNotFound {
		t.Fatalf("repeated start: %d", page.StatusCode)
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

func TestOAuthBindingsDoNotOverwriteParallelAttempts(t *testing.T) {
	oauth := connector.NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	first, err := oauth.StartPreconfigured(context.Background(), "tg:1", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	second, err := oauth.StartPreconfigured(context.Background(), "tg:1", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	srv, client := newConnectorTestServer(t, oauth, "github")
	states := []string{stateFromStart(t, first), stateFromStart(t, second)}
	cookies := make([]*http.Cookie, 0, 2)
	for _, state := range states {
		resp, err := client.Post(srv.URL+"/oauth/github/go/"+state, "application/x-www-form-urlencoded", nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusFound || len(resp.Cookies()) != 1 {
			t.Fatalf("unexpected response: %d %v", resp.StatusCode, resp.Cookies())
		}
		cookies = append(cookies, resp.Cookies()[0])
		resp.Body.Close()
	}
	if cookies[0].Name == cookies[1].Name {
		t.Fatal("parallel attempts overwrite the same cookie")
	}
	for i, state := range states {
		r := httptest.NewRequest(http.MethodGet, "/oauth/github/callback", nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		if got := oauthBindingCookie(r, "github", state); got != cookies[i].Value {
			t.Fatalf("binding %d resolved incorrectly", i)
		}
	}
}
