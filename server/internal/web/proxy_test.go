package web

import (
	"github.com/rauan/ziz/internal/httpx"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedProxyMiddlewarePassesClientIP(t *testing.T) {
	s := testServer()
	if err := s.SetTrustedProxies("127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	s.Handle("GET /ip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(httpx.ClientIP(r))) })
	for _, tc := range []struct{ peer, header, want string }{
		{"127.0.0.1:5000", "198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:5001", "198.51.100.2", "198.51.100.2"},
		{"203.0.113.1:5000", "198.51.100.3", "203.0.113.1"},
	} {
		req := httptest.NewRequest("GET", "/ip", nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Forwarded-For", tc.header)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if got := rec.Body.String(); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.peer, got, tc.want)
		}
	}
}
