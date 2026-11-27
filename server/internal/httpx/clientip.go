package httpx

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type clientIPKey struct{}

type TrustedProxies struct{ prefixes []netip.Prefix }

// ParseTrustedProxies accepts comma-separated IP addresses and CIDR prefixes.
// Empty config trusts no proxy. Only proxies that sanitize X-Forwarded-For
// must be configured, and the backend must not be reachable around them.
func ParseTrustedProxies(raw string) (TrustedProxies, error) {
	var t TrustedProxies
	if strings.TrimSpace(raw) == "" {
		return t, nil
	}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if addr, err := netip.ParseAddr(item); err == nil {
			t.prefixes = append(t.prefixes, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			return TrustedProxies{}, fmt.Errorf("invalid trusted proxy %q", item)
		}
		t.prefixes = append(t.prefixes, p.Masked())
	}
	return t, nil
}

func (t TrustedProxies) contains(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range t.prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
func peerIP(remote string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

// Resolve walks XFF from the nearest trusted hop to the first untrusted hop.
// Any malformed header falls back to the socket peer.
func (t TrustedProxies) Resolve(r *http.Request) string {
	peer, ok := peerIP(r.RemoteAddr)
	if !ok {
		return "unknown"
	}
	if !t.contains(peer) {
		return peer.String()
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return peer.String()
	}
	chain := strings.Split(strings.Join(values, ","), ",")
	if len(chain) > 64 {
		return peer.String()
	}
	ips := make([]netip.Addr, len(chain))
	for i, item := range chain {
		ip, err := netip.ParseAddr(strings.TrimSpace(item))
		if err != nil {
			return peer.String()
		}
		ips[i] = ip.Unmap()
	}
	current := peer
	for i := len(ips) - 1; i >= 0 && t.contains(current); i-- {
		current = ips[i]
	}
	return current.String()
}

func (t TrustedProxies) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, t.Resolve(r))))
	})
}
func ClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPKey{}).(string); ok {
		return ip
	}
	ip, ok := peerIP(r.RemoteAddr)
	if !ok {
		return "unknown"
	}
	return ip.String()
}
