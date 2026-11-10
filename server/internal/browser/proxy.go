package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const proxyDialAttemptTimeout = 3 * time.Second

// ForwardProxy is a process-local forward proxy used only by Chromium. It
// resolves a name once, rejects private destinations, and dials the checked IP
// directly so a DNS rebinding response cannot redirect the connection later.
type ForwardProxy struct {
	listener net.Listener
	server   *http.Server
	resolve  func(context.Context, string) ([]netip.Addr, error)
	dial     func(context.Context, string, string) (net.Conn, error)
	log      *slog.Logger
	close    sync.Once
}

func StartForwardProxy() (*ForwardProxy, error) {
	return StartForwardProxyWithLogger(nil)
}

// StartForwardProxyWithLogger starts the private Chromium-only proxy. Its log
// records destinations without paths or query strings.
func StartForwardProxyWithLogger(log *slog.Logger) (*ForwardProxy, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("browser proxy: listen: %w", err)
	}
	p := newForwardProxy(listener, func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}, (&net.Dialer{Timeout: 15 * time.Second}).DialContext)
	p.log = log
	go func() { _ = p.server.Serve(listener) }()
	return p, nil
}

func newForwardProxy(listener net.Listener, resolve func(context.Context, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) *ForwardProxy {
	p := &ForwardProxy{listener: listener, resolve: resolve, dial: dial}
	p.server = &http.Server{Handler: http.HandlerFunc(p.serveHTTP), ReadHeaderTimeout: 5 * time.Second}
	return p
}

func (p *ForwardProxy) Addr() string { return p.listener.Addr().String() }

func (p *ForwardProxy) Close() error {
	var err error
	p.close.Do(func() {
		err = errors.Join(p.server.Close(), p.listener.Close())
	})
	return err
}

func (p *ForwardProxy) serveHTTP(w http.ResponseWriter, r *http.Request) {
	host, port, err := requestHostPort(r)
	if err != nil {
		p.warn("browser proxy rejected invalid destination", "err", err)
		http.Error(w, "invalid proxy destination", http.StatusBadRequest)
		return
	}
	ips, err := p.checkedIPs(r.Context(), host)
	if err != nil {
		p.warn("browser proxy blocked destination", "host", host, "port", port, "err", err)
		http.Error(w, "proxy blocked destination", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r, host, ips, port)
		return
	}
	if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		http.Error(w, "proxy requires an absolute HTTP URL", http.StatusBadRequest)
		return
	}
	p.forward(w, r, host, ips, port)
}

func (p *ForwardProxy) warn(msg string, args ...any) {
	if p.log != nil {
		p.log.Warn(msg, args...)
	}
}

func requestHostPort(r *http.Request) (host, port string, err error) {
	port = "80"
	raw := r.Host
	if r.Method != http.MethodConnect && r.URL != nil {
		raw = r.URL.Host
		if r.URL.Scheme == "https" {
			port = "443"
		}
	}
	if raw == "" {
		return "", "", errors.New("empty host")
	}
	if h, p, splitErr := net.SplitHostPort(raw); splitErr == nil {
		host, port = h, p
	} else if strings.Contains(raw, ":") {
		return "", "", splitErr
	} else {
		host = raw
	}
	if host == "" {
		return "", "", errors.New("empty host")
	}
	n, parseErr := strconv.ParseUint(port, 10, 16)
	if parseErr != nil || n == 0 {
		return "", "", errors.New("invalid port")
	}
	return host, strconv.FormatUint(n, 10), nil
}

func (p *ForwardProxy) checkedIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if blockedIP(ip) {
			return nil, errors.New("private IP")
		}
		return []netip.Addr{ip}, nil
	}
	ips, err := p.resolve(ctx, strings.TrimSuffix(host, "."))
	if err != nil || len(ips) == 0 {
		return nil, errors.New("DNS lookup failed")
	}
	for _, ip := range ips {
		if blockedIP(ip.Unmap()) {
			return nil, errors.New("private IP")
		}
	}
	return preferIPv4(ips), nil
}

func preferIPv4(ips []netip.Addr) []netip.Addr {
	ordered := make([]netip.Addr, 0, len(ips))
	for _, raw := range ips {
		ip := raw.Unmap()
		if ip.Is4() {
			ordered = append(ordered, ip)
		}
	}
	for _, raw := range ips {
		ip := raw.Unmap()
		if !ip.Is4() {
			ordered = append(ordered, ip)
		}
	}
	return ordered
}

func blockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip.Is4() {
		return netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
	}
	return false
}

func (p *ForwardProxy) dialChecked(ctx context.Context, ips []netip.Addr, port string) (net.Conn, error) {
	var last error
	for _, ip := range ips {
		attemptCtx, cancel := context.WithTimeout(ctx, proxyDialAttemptTimeout)
		conn, err := p.dial(attemptCtx, "tcp", net.JoinHostPort(ip.String(), port))
		cancel()
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, fmt.Errorf("proxy dial checked address: %w", last)
}

func (p *ForwardProxy) connect(w http.ResponseWriter, r *http.Request, host string, ips []netip.Addr, port string) {
	upstream, err := p.dialChecked(r.Context(), ips, port)
	if err != nil {
		p.warn("browser proxy connection failed", "host", host, "port", port, "err", err)
		http.Error(w, "proxy destination unavailable", http.StatusBadGateway)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "proxy streaming unavailable", http.StatusInternalServerError)
		return
	}
	client, rw, err := hijacker.Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	_, _ = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
	_ = rw.Flush()
	go func() { _, _ = io.Copy(upstream, client); _ = upstream.Close() }()
	go func() { _, _ = io.Copy(client, upstream); _ = client.Close() }()
}

func (p *ForwardProxy) forward(w http.ResponseWriter, r *http.Request, host string, ips []netip.Addr, port string) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Authorization")
	out.Header.Del("Proxy-Connection")
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return p.dialChecked(ctx, ips, port)
		},
	}
	defer transport.CloseIdleConnections()
	resp, err := transport.RoundTrip(out)
	if err != nil {
		p.warn("browser proxy connection failed", "host", host, "port", port, "err", err)
		http.Error(w, "proxy destination unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
