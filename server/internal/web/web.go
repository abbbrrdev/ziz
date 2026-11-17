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
)

const (
	maxBody    = 1 << 20 // 1 MiB: OAuth callbacks and webhooks are small
	reqTimeout = 20 * time.Second
)

// Server is a router other packages register public routes on
// (/oauth/<provider>/callback, /hooks/<provider>, …).
type Server struct {
	mux       *http.ServeMux
	log       *slog.Logger
	publicURL string
}

// New creates the router with its always-on routes (health check, home,
// privacy policy). publicURL (ZIZ_PUBLIC_URL) may be empty in development —
// URL then returns a path relative to whatever host is actually serving it.
func New(publicURL string, log *slog.Logger) *Server {
	s := &Server{mux: http.NewServeMux(), log: log, publicURL: strings.TrimRight(publicURL, "/")}
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, http.StatusOK, "ok")
	})
	s.mux.HandleFunc("GET /{$}", homePage)
	s.mux.HandleFunc("GET /privacy", privacyPage)
	return s
}

// Handle registers a public route. pattern follows net/http's ServeMux
// syntax, e.g. "GET /oauth/google/callback".
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, h)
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
	return s.logged(http.TimeoutHandler(s.limitBody(s.securityHeaders(s.mux)), reqTimeout, "timeout"))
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

func writeHTML(w http.ResponseWriter, status int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title></head>
<body style="font-family:-apple-system,system-ui,sans-serif;max-width:640px;margin:48px auto;padding:0 16px;line-height:1.5">
<h1>%s</h1>%s</body></html>`, title, title, body)
}

// WriteHTML renders a one-off page for routes registered elsewhere (e.g. the
// Google OAuth callback), using the same minimal styling as the built-in pages.
func WriteHTML(w http.ResponseWriter, status int, title, body string) {
	writeHTML(w, status, title, body)
}

func homePage(w http.ResponseWriter, _ *http.Request) {
	writeHTML(w, http.StatusOK, "Ziz", "<p>Ziz — персональный ИИ-помощник в Telegram и WhatsApp.</p><p><a href=\"/privacy\">Политика конфиденциальности</a></p>")
}

func privacyPage(w http.ResponseWriter, _ *http.Request) {
	writeHTML(w, http.StatusOK, "Политика конфиденциальности Ziz", `
<p>Ziz — личный ИИ-помощник одного человека (закрытый тест). Этот сервер обрабатывает только
данные тех, кто сам обратился к Ziz в Telegram или WhatsApp.</p>
<p>Если ты подключаешь почту: Ziz читает и отправляет письма только по твоей просьбе в чате,
хранит токен доступа к твоему аккаунту Google в зашифрованном виде и не передаёт его и
содержимое писем третьим лицам. Отключить доступ можно в любой момент фразой «отключи почту»
в чате с Ziz.</p>
<p>Деньги и данные банковских карт никогда не проходят через Ziz.</p>
<p>Вопросы — автору Ziz напрямую.</p>`)
}
