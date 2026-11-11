// Package netguard protects server-side requests to user-supplied endpoints
// from SSRF and DNS rebinding. It deliberately accepts HTTPS public hosts
// only, and checks the address again at the moment of the TCP connection.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// BlockedIP reports whether an address must never be contacted by a
// user-configured HTTP endpoint. CGNAT includes Tailscale's 100.64/10 range.
func BlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return ip.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

// ValidateHTTPSURL checks syntax, scheme and the current DNS result. The
// transport returned by NewHTTPClient performs the same address check at dial
// time, so a DNS answer cannot be trusted merely because it passed here.
func ValidateHTTPSURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("URL must be HTTPS")
	}
	_, err = ResolvePublic(ctx, u.Hostname())
	return err
}

// ResolvePublic resolves host and rejects the entire result if any returned
// address is not globally routable. That avoids choosing a convenient public
// answer from a DNS response which also contains an internal address.
func ResolvePublic(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(strings.TrimSuffix(host, ".")); err == nil {
		if BlockedIP(ip) {
			return nil, errors.New("destination resolves to a private or loopback address")
		}
		return []netip.Addr{ip.Unmap()}, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(host, "."))
	if err != nil || len(ips) == 0 {
		if err != nil {
			return nil, fmt.Errorf("resolve destination: %w", err)
		}
		return nil, errors.New("resolve destination: no addresses")
	}
	for _, ip := range ips {
		if BlockedIP(ip) {
			return nil, errors.New("destination resolves to a private or loopback address")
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

// NewHTTPClient returns an HTTP client for a user-supplied HTTPS endpoint.
// Its transport resolves the host itself and dials the checked numeric address
// directly. Control repeats the check immediately before connect, which is the
// final protection if a caller supplies a literal address or the dial path is
// changed later.
func NewHTTPClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = DialPublicContext
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: CheckRedirect}
}

// CheckRedirect permits only another guarded HTTPS URL. http.Client invokes
// it for every redirect hop before making the next request.
func CheckRedirect(req *http.Request, _ []*http.Request) error {
	return ValidateHTTPSURL(req.Context(), req.URL.String())
}

// NoRedirect returns a copy of client that refuses redirects. Use it for OAuth
// token requests so a code or client secret can never be forwarded elsewhere.
func NoRedirect(client *http.Client) *http.Client {
	if client == nil {
		client = NewHTTPClient(15 * time.Second)
	}
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("redirected OAuth token endpoint is not allowed")
	}
	return &clone
}

// DialPublicContext resolves a hostname, verifies every answer, and connects
// to the numeric answer itself. A rebinding response cannot switch the
// connection to a private address after validation.
func DialPublicContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid destination: %w", err)
	}
	ips, err := ResolvePublic(ctx, host)
	if err != nil {
		return nil, err
	}
	var last error
	for _, ip := range ips {
		dialer := net.Dialer{Timeout: 15 * time.Second, Control: rejectBlockedAtConnect}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, fmt.Errorf("dial checked destination: %w", last)
}

func rejectBlockedAtConnect(_ string, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || BlockedIP(ip) {
		return errors.New("connection to private or invalid address is not allowed")
	}
	return nil
}
