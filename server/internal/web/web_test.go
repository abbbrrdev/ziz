package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testServer() *Server {
	return New("https://ziz.example.kz", slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestHealthz(t *testing.T) {
	s := testServer()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if h := resp.Header.Get("X-Frame-Options"); h != "DENY" {
		t.Fatalf("missing security header, got %q", h)
	}
}

func TestHomeAndPrivacy(t *testing.T) {
	s := testServer()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	for _, path := range []string{"/", "/privacy"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Ziz") {
			t.Fatalf("%s: status=%d body=%q", path, resp.StatusCode, b)
		}
	}
}

func TestCustomRoute(t *testing.T) {
	s := testServer()
	s.Handle("GET /oauth/google/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("code=" + r.URL.Query().Get("code")))
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/oauth/google/callback?code=abc&state=xyz")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "code=abc" {
		t.Fatalf("got %q", b)
	}
}

func TestURL(t *testing.T) {
	s := testServer()
	if got := s.URL("/oauth/google/callback"); got != "https://ziz.example.kz/oauth/google/callback" {
		t.Fatalf("got %q", got)
	}
	dev := New("", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got := dev.URL("/x"); got != "/x" {
		t.Fatalf("dev URL: got %q", got)
	}
}

func TestSafeLogPathRedactsBrowserSecrets(t *testing.T) {
	for in, want := range map[string]string{"/s/bearer-token": "/s/[redacted]", "/s/view/session-secret/shot": "/s/view/[redacted]/shot", "/s/redeem": "/s/redeem", "/i/secret-slug/qr.svg": "/i/[redacted]/qr.svg", "/h/secret": "/h/[redacted]", "/d/secret": "/d/[redacted]", "/l/secret": "/l/[redacted]", "/r/secret": "/r/[redacted]", "/cal/secret.ics": "/cal/[redacted]", "/connectors/add/secret": "/connectors/add/[redacted]", "/v1/mobile/files/secret": "/v1/mobile/files/[redacted]", "/oauth/google/start/secret": "/oauth/google/start/[redacted]", "/oauth/github/go/secret": "/oauth/github/go/[redacted]", "/my-data/secret": "/my-data/[redacted]"} {
		if got := safeLogPath(in); got != want {
			t.Fatalf("safeLogPath(%q)=%q want %q", in, got, want)
		}
	}
}

func TestBodyTooLarge(t *testing.T) {
	s := testServer()
	s.Handle("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	big := bytes.Repeat([]byte("x"), maxBody+1)
	resp, err := http.Post(srv.URL+"/echo", "text/plain", bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, want 413", resp.StatusCode)
	}
}

func TestAccessLogOmitsBearerAndQuery(t *testing.T) {
	var logs bytes.Buffer
	s := New("", slog.New(slog.NewTextHandler(&logs, nil)))
	req := httptest.NewRequest(http.MethodGet, "/d/path-secret?token=query-secret", nil)
	s.Handler().ServeHTTP(httptest.NewRecorder(), req)
	if strings.Contains(logs.String(), "path-secret") || strings.Contains(logs.String(), "query-secret") {
		t.Fatalf("access log leaked a secret: %s", logs.String())
	}
}
