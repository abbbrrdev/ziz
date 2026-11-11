package browser

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/netguard"
)

func TestForwardProxyBlocksForbiddenAddresses(t *testing.T) {
	p := newForwardProxy(nil, func(context.Context, string) ([]netip.Addr, error) { return nil, fmt.Errorf("no DNS") }, nil)
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "100.64.0.1", "169.254.1.1", "224.0.0.1", "0.0.0.0", "::1", "fd00::1", "fe80::1"} {
		ip, err := netipParse(raw)
		if err != nil || !netguard.BlockedIP(ip) {
			t.Fatalf("%s must be blocked: %v", raw, err)
		}
	}
	if got, err := p.checkedIPs(context.Background(), "public.test"); err == nil || got != nil {
		t.Fatalf("nil resolver accepted destination: %v %v", got, err)
	}
}

func TestForwardProxyBlocksDNSLoopback(t *testing.T) {
	p := newForwardProxy(nil, func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}, nil)
	if _, err := p.checkedIPs(context.Background(), "attacker.example"); err == nil {
		t.Fatal("DNS response to loopback was accepted")
	}
}

func TestForwardProxyPrefersIPv4WhenIPv6IsUnavailable(t *testing.T) {
	p := newForwardProxy(nil, func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("2001:4860:4860::8888"), netip.MustParseAddr("1.1.1.1")}, nil
	}, nil)
	ips, err := p.checkedIPs(context.Background(), "public.example")
	if err != nil {
		t.Fatal(err)
	}
	var attempted []string
	p.dial = func(_ context.Context, _ string, addr string) (net.Conn, error) {
		attempted = append(attempted, addr)
		if strings.Contains(addr, "2001:") {
			return nil, fmt.Errorf("IPv6 route unavailable")
		}
		client, peer := net.Pipe()
		_ = peer.Close()
		return client, nil
	}
	conn, err := p.dialChecked(context.Background(), ips, "443")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if got, want := attempted, []string{"1.1.1.1:443"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("dial attempts = %v, want IPv4 first %v", got, want)
	}
}

func TestForwardProxyLogsBlockedDestinationWithoutQuery(t *testing.T) {
	var logs bytes.Buffer
	p := newForwardProxy(nil, nil, nil)
	p.log = slog.New(slog.NewTextHandler(&logs, nil))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/private?card=never-log-this", nil)
	rr := httptest.NewRecorder()
	p.serveHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("blocked request status = %d", rr.Code)
	}
	if got := logs.String(); !strings.Contains(got, "127.0.0.1") || strings.Contains(got, "never-log-this") || strings.Contains(got, "card=") {
		t.Fatalf("unsafe proxy log: %q", got)
	}
}

func TestForwardProxyConnectsHTTPSOverCheckedIP(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer upstream.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := newForwardProxy(listener, func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}, func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "1.1.1.1:443" {
			return nil, fmt.Errorf("proxy dialed unchecked address %q", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
	})
	go func() { _ = p.server.Serve(listener) }()
	defer p.Close()

	conn, err := net.DialTimeout("tcp", p.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err = fmt.Fprint(conn, "CONNECT public.example:443 HTTP/1.1\r\nHost: public.example:443\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT = %v, %v", resp, err)
	}
	tunnel := tls.Client(&bufferedConn{Conn: conn, reader: br}, &tls.Config{ServerName: "public.example", InsecureSkipVerify: true}) // test server certificate
	if err = tunnel.Handshake(); err != nil {
		t.Fatal(err)
	}
	if _, err = fmt.Fprint(tunnel, "GET / HTTP/1.1\r\nHost: public.example\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	answer, err := io.ReadAll(tunnel)
	if err != nil || string(answer) == "" || !contains(string(answer), "ok") {
		t.Fatalf("HTTPS through proxy = %q, %v", answer, err)
	}
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func netipParse(raw string) (netip.Addr, error) { return netip.ParseAddr(raw) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }
