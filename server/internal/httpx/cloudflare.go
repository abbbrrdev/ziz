package httpx

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
)

// CloudflareMiddleware trusts a single CF-Connecting-IP only from a loopback peer.
// It deliberately ignores X-Forwarded-For on the dedicated tunnel listener.
func CloudflareMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, ok := peerIP(r.RemoteAddr)
		ip := "unknown"
		if ok {
			ip = peer.String()
			values := r.Header.Values("CF-Connecting-IP")
			if peer.IsLoopback() && len(values) == 1 {
				if addr, err := netip.ParseAddr(strings.TrimSpace(values[0])); err == nil && addr.Zone() == "" {
					ip = addr.Unmap().String()
				}
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, ip)))
	})
}
