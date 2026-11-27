// Package web serves Ziz's public HTTPS endpoints — OAuth callbacks today,
// webhooks and one-time links later — on an address separate from the local
// control panel (127.0.0.1:8787, which has no password). See
// docs/tasks/00-public-url.md: a reverse proxy (Cloudflare Tunnel, Tailscale
// Funnel) terminates TLS and forwards to ZIZ_PUBLIC_ADDR.
package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rauan/ziz/internal/httpx"
	"github.com/rauan/ziz/internal/i18n"
)

const (
	// maxBody bounds every request body on this server. Most routes (OAuth
	// callbacks, webhooks) are tiny; the mobile app's multipart photo upload
	// (internal/mobileapi, задача 48) is the largest legitimate body, hence
	// 10 MiB rather than 1.
	maxBody    = 10 << 20
	reqTimeout = 60 * time.Second // the mobile app's chat send waits up to 60s for the model
)

// Server is a router other packages register public routes on
// (/oauth/<provider>/callback, /hooks/<provider>, …).
type Server struct {
	engine         *gin.Engine
	log            *slog.Logger
	publicURL      string
	trustedProxies httpx.TrustedProxies
}

// New creates the router with its always-on routes (health check, home,
// privacy policy). publicURL (ZIZ_PUBLIC_URL) may be empty in development —
// URL then returns a path relative to whatever host is actually serving it.
func New(publicURL string, log *slog.Logger) *Server {
	s := &Server{engine: httpx.NewEngine(), log: log, publicURL: strings.TrimRight(publicURL, "/")}
	s.Handle("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, http.StatusOK, "ok")
	})
	s.Handle("GET /{$}", homePage)
	s.Handle("GET /privacy", s.handlePrivacy)
	return s
}

// Handle registers a public route. pattern follows net/http's ServeMux
// syntax, e.g. "GET /oauth/google/callback".
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	httpx.Handle(s.engine, pattern, h)
}

// URL turns an absolute path into a full public URL, e.g. for OAuth redirect_uri.
func (s *Server) URL(path string) string {
	if s.publicURL == "" {
		return path
	}
	return s.publicURL + path
}

// Handler wraps the router with the shared middleware: body size limit,
// per-request timeout, safe logging (no query string — OAuth codes live
// there) and basic security headers.
func (s *Server) Handler() http.Handler {
	return s.logged(s.trustedProxies.Middleware(s.sharedHandler()))
}

// TunnelHandler serves the same routes with Cloudflare-specific client IP handling.
func (s *Server) TunnelHandler() http.Handler {
	return s.logged(httpx.CloudflareMiddleware(s.sharedHandler()))
}

func (s *Server) sharedHandler() http.Handler {
	return http.TimeoutHandler(s.limitBody(s.securityHeaders(s.engine)), reqTimeout, "timeout")
}

func (s *Server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", defaultCSP)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("web", "method", r.Method, "path", safeLogPath(r.URL.Path), "status", rec.status, "took", time.Since(start).Round(time.Millisecond))
	})
}

func safeLogPath(path string) string {
	parts := strings.Split(path, "/")
	// Treat all dynamic bearer path components as secrets, including unknown suffixes.
	if len(parts) >= 3 && (parts[1] == "h" || parts[1] == "cal" || parts[1] == "d" || parts[1] == "l" || parts[1] == "r") {
		parts[2] = "[redacted]"
		return strings.Join(parts, "/")
	}
	if len(parts) >= 4 && parts[1] == "connectors" && parts[2] == "add" {
		parts[3] = "[redacted]"
		return strings.Join(parts, "/")
	}
	if len(parts) >= 5 && ((parts[1] == "oauth" && (parts[3] == "start" || parts[3] == "go")) || (parts[1] == "v1" && parts[2] == "mobile" && parts[3] == "files")) {
		parts[4] = "[redacted]"
		return strings.Join(parts, "/")
	}
	if len(parts) >= 3 && parts[1] == "i" {
		parts[2] = "[redacted]" // mini-site slug is an invitation secret
		return strings.Join(parts, "/")
	}
	if len(parts) >= 3 && parts[1] == "s" && parts[2] != "redeem" && parts[2] != "view" {
		return "/s/[redacted]"
	}
	if len(parts) >= 4 && parts[1] == "s" && parts[2] == "view" {
		parts[3] = "[redacted]"
		return strings.Join(parts, "/")
	}
	if len(parts) >= 3 && parts[1] == "my-data" {
		parts[2] = "[redacted]"
		return strings.Join(parts, "/")
	}
	return path
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprint(w, body)
}

func writeHTML(w http.ResponseWriter, status int, lang, title, body string) {
	renderHTML(w, status, lang, title, body, true)
}

// WriteHTML renders a one-off page for routes registered elsewhere (e.g. the
// Google OAuth callback, internal/app/connector.go), using the same minimal
// styling as the built-in pages. body must be trusted HTML; escape all dynamic
// values before inserting them. For plain text use WriteMessage.
// lang is internal/i18n's code (e.g. from
// store.User.Lang via the link's owner, or "ru" where a caller hasn't been
// updated to resolve a real one yet — see docs/tasks/52-i18n.md's report).
func WriteHTML(w http.ResponseWriter, status int, lang, title, body string) {
	writeHTML(w, status, lang, title, body)
}

func homePage(w http.ResponseWriter, r *http.Request) {
	lang := i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
	writeHTML(w, http.StatusOK, lang, "Ziz", i18n.T(lang, "web.home_body"))
}
