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
	mux.HandleFunc("GET /oauth/"+provider+"/go/{state}", func(w http.ResponseWriter, r *http.Request) {
		a.handleConnectorOAuthGo(w, r, oauth, provider)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return srv, client
}

// TestConnectorOAuthStartIsAnOGPreviewThatNeverSpendsState is the core of
// задача: a chat app builds its link preview with a GET on the link Ziz
// sends, so that GET must render Ziz's own og:title/og:image (not the
// provider's) and must never consume the one-time pending auth — repeating
// it any number of times still leaves a working flow. Only GET .../go, which
// nothing in a page the preview fetcher sees links to except the button and
// the meta refresh, sets the session-binding cookie and leaves to GitHub.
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
	goResp, err := client.Get(srv.URL + "/oauth/github/go/" + stateFromStart(t, start))
	if err != nil {
		t.Fatal(err)
	}
	defer goResp.Body.Close()
	if goResp.StatusCode != http.StatusFound || !strings.HasPrefix(goResp.Header.Get("Location"), "https://github.com/login/oauth/authorize?") {
		t.Fatalf("go response = %d %q", goResp.StatusCode, goResp.Header.Get("Location"))
	}
	cookies := goResp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "ziz_oauth_github" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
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
func TestConnectorOAuthGoTwiceStillResolves(t *testing.T) {
	oauth := connector.NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	start, err := oauth.StartPreconfigured(context.Background(), "tg:1", "github", "https://1.1.1.1/mcp", "client", "secret")
	if err != nil {
		t.Fatal(err)
	}
	srv, client := newConnectorTestServer(t, oauth, "github")
	state := stateFromStart(t, start)

	for i := 0; i < 2; i++ {
		resp, err := client.Get(srv.URL + "/oauth/github/go/" + state)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("go %d: status %d", i, resp.StatusCode)
		}
		resp.Body.Close()
	}

	if _, _, _, _, ok := oauth.StartAuthorization(state); !ok {
		t.Fatal("two GETs to /go must not spend the pending auth; the real callback still needs it")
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
