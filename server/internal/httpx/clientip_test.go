package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPTrustedProxyChain(t *testing.T) {
	proxy, err := ParseTrustedProxies("127.0.0.1, 10.0.0.0/8, ::1")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ peer, xff, want string }{
		{"198.51.100.1:1234", "203.0.113.9", "198.51.100.1"},
		{"127.0.0.1:1234", "203.0.113.9", "203.0.113.9"},
		{"127.0.0.1:1234", "192.0.2.1, 203.0.113.9, 10.0.0.2", "203.0.113.9"},
		{"[::1]:1234", "2001:db8::2", "2001:db8::2"},
		{"127.0.0.1:1234", "203.0.113.9, broken", "127.0.0.1"},
		{"127.0.0.1:1234", "", "127.0.0.1"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Forwarded-For", tc.xff)
		if got := proxy.Resolve(req); got != tc.want {
			t.Errorf("%q %q: got %q want %q", tc.peer, tc.xff, got, tc.want)
		}
	}
	if _, err := ParseTrustedProxies("bad/cidr"); err == nil {
		t.Fatal("invalid proxy accepted")
	}
	empty, _ := ParseTrustedProxies("")
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.2")
	if got := empty.Resolve(req); got != "127.0.0.1" {
		t.Fatalf("default trusted a header: %s", got)
	}
}
