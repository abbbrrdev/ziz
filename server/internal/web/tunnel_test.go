package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/httpx"
)

func TestTunnelClientIPIsolation(t *testing.T) {
	s := New("", slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Handle("GET /client", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(httpx.ClientIP(r))) })
	cases := []struct {
		name, peer string
		headers    []string
		tunnel     bool
		want       string
	}{
		{"tunnel IPv4", "127.0.0.1:1234", []string{"203.0.113.5"}, true, "203.0.113.5"},
		{"tunnel IPv6", "[::1]:1234", []string{"2001:db8::1"}, true, "2001:db8::1"},
		{"untrusted peer", "192.0.2.1:1234", []string{"203.0.113.5"}, true, "192.0.2.1"},
		{"malformed", "127.0.0.1:1234", []string{"203.0.113.5, 203.0.113.6"}, true, "127.0.0.1"},
		{"duplicate", "127.0.0.1:1234", []string{"203.0.113.5", "203.0.113.6"}, true, "127.0.0.1"},
		{"missing", "127.0.0.1:1234", nil, true, "127.0.0.1"},
		{"public listener", "127.0.0.1:1234", []string{"203.0.113.5"}, false, "127.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/client", nil)
			req.RemoteAddr = tc.peer
			for _, value := range tc.headers {
				req.Header.Add("CF-Connecting-IP", value)
			}
			req.Header.Set("X-Forwarded-For", "198.51.100.1")
			rec := httptest.NewRecorder()
			handler := s.Handler()
			if tc.tunnel {
				handler = s.TunnelHandler()
			}
			handler.ServeHTTP(rec, req)
			if got := rec.Body.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
