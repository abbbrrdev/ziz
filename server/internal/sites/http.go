package sites

import (
	"context"
	"fmt"
	"html"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/sites/templates"
)

const siteCSP = "default-src 'none'; img-src https: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; form-action 'self'; base-uri 'none'"

// Notify is deliberately a fixed-text callback. RSVP text never enters a
// model prompt or public page, and the caller must not log personal details.
type Notify func(context.Context, string, string)

type Handler struct {
	service *Service
	notify  Notify
	now     func() time.Time
	mu      sync.Mutex
	hits    map[string]rateHit
}

type rateHit struct {
	start time.Time
	count int
}

func NewHandler(service *Service, notify Notify) *Handler {
	return &Handler{service: service, notify: notify, now: time.Now, hits: map[string]rateHit{}}
}

// ServeHTTP handles both GET /i/{slug} and the same-path RSVP form POST.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "" || strings.Contains(slug, "/") {
		http.NotFound(w, r)
		return
	}
	site, ok := h.service.Public(slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.render(w, site.Content)
	case http.MethodPost:
		h.submit(w, r, site)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ServeQR returns a printable QR SVG for the same opaque public URL. It is
// deliberately a separate endpoint so the self-contained invitation HTML
// stays independent of server-generated assets.
func (h *Handler) ServeQR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	slug := r.PathValue("slug")
	if _, ok := h.service.Public(slug); !ok {
		http.NotFound(w, r)
		return
	}
	svg, err := qrSVG(h.service.URL(slug))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (h *Handler) render(w http.ResponseWriter, content templates.SiteContent) {
	html, err := templates.RenderString(content)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", siteCSP)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request, site Site) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("website") != "" {
		// Bots should not learn whether a hit was recorded.
		thankYou(w)
		return
	}
	if !h.allow(clientIP(r), site.Slug) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "слишком много ответов", http.StatusTooManyRequests)
		return
	}
	name, answer, wish := strings.TrimSpace(r.PostForm.Get("name")), r.PostForm.Get("answer"), r.PostForm.Get("wish")
	guests, err := strconv.Atoi(r.PostForm.Get("guests"))
	if name == "" || utf8.RuneCountInString(name) > 80 || (answer != "yes" && answer != "maybe" && answer != "no") || err != nil || guests < 1 || guests > 20 || utf8.RuneCountInString(wish) > 600 {
		http.Error(w, "проверьте ответ", http.StatusBadRequest)
		return
	}
	_, saved, err := h.service.Submit(site.Slug, RSVP{Name: clip(name, 80), Answer: answer, Guests: guests, Wish: clip(wish, 600)})
	if IsNotFound(err) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "не удалось сохранить ответ", http.StatusInternalServerError)
		return
	}
	if h.notify != nil {
		h.notify(r.Context(), site.Owner, rsvpNotification(saved))
	}
	thankYou(w)
}

// allow permits five submissions per IP/site/minute. The slug is included so
// a popular event cannot block a person from replying to another invitation.
func (h *Handler) allow(ip, slug string) bool {
	now := h.now()
	key := ip + "\x00" + slug
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, hit := range h.hits {
		if now.Sub(hit.start) >= time.Minute {
			delete(h.hits, k)
		}
	}
	hit := h.hits[key]
	if hit.start.IsZero() || now.Sub(hit.start) >= time.Minute {
		h.hits[key] = rateHit{start: now, count: 1}
		return true
	}
	if hit.count >= 5 {
		return false
	}
	hit.count++
	h.hits[key] = hit
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func rsvpNotification(v RSVP) string {
	answer := map[string]string{"yes": "приду", "maybe": "пока не уверен", "no": "не смогу"}[v.Answer]
	var b strings.Builder
	fmt.Fprintf(&b, "Новый ответ на приглашение:\n%s — %s, гостей: %d", messageText(v.Name), answer, v.Guests)
	if v.Wish != "" {
		b.WriteString("\nПожелание: ")
		b.WriteString(messageText(v.Wish))
	}
	return b.String()
}

// Router.Send interprets Ziz's tiny Markdown dialect on every channel. RSVP
// values are untrusted person input, so neutralize its delimiters before the
// fixed notification reaches that renderer.
func messageText(s string) string {
	return strings.NewReplacer("[", "［", "]", "］", "(", "（", ")", "）", "*", "＊", "_", "＿", "`", "｀", "#", "＃").Replace(s)
}

func thankYou(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "<!doctype html><html lang=\"ru\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Спасибо</title><body style=\"font-family:system-ui,sans-serif;max-width:34rem;margin:12vh auto;padding:0 1.5rem;text-align:center\"><h1>Спасибо за ответ</h1><p>Организаторы получат его.</p></body></html>")
}

// EscapeRSVPText is kept for callers that render RSVP data in a future
// owner-facing HTML view. Notifications are plain text today.
func EscapeRSVPText(s string) string { return html.EscapeString(s) }
