package sites

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/httpx"
	"github.com/rauan/ziz/internal/sites/templates"
)

const siteCSP = "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

type Notify func(context.Context, string, string)

type Handler struct {
	service *Service
	notify  Notify
	now     func() time.Time
	mu      sync.Mutex
	hits    map[string]rateBucket
	notices map[string]noticeWindow
}

type rateBucket struct {
	tokens float64
	last   time.Time
}
type noticeWindow struct {
	start        time.Time
	first, extra int
	timer        *time.Timer
}

func NewHandler(service *Service, notify Notify) *Handler {
	return &Handler{service: service, notify: notify, now: time.Now, hits: map[string]rateBucket{}, notices: map[string]noticeWindow{}}
}

// ServeHTTP handles both GET /i/{slug} and the same-path RSVP form POST.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	siteHeaders(w)
	slug := r.PathValue("slug")
	if slug == "" || strings.Contains(slug, "/") {
		writeNotFound(w)
		return
	}
	site, ok := h.service.Public(slug)
	if !ok {
		writeNotFound(w)
		return
	}
	if site.RedirectURL != "" {
		http.Redirect(w, r, site.RedirectURL, http.StatusFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.render(w, siteContentForRender(site))
	case http.MethodPost:
		// A non-RSVP page is indistinguishable from an unknown slug to scanners.
		if !site.Content.RSVP {
			writeNotFound(w)
			return
		}
		h.submit(w, r, site)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) ServeQR(w http.ResponseWriter, r *http.Request) {
	siteHeaders(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	slug := r.PathValue("slug")
	if _, ok := h.service.Public(slug); !ok || !h.service.QREnabled() {
		http.NotFound(w, r)
		return
	}
	svg, err := qrSVG(h.service.URL(slug))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

// ServePhoto only serves a JPEG decoded from an owner chat upload and linked
// to this public site. A hidden site has no media surface either.
func (h *Handler) ServePhoto(w http.ResponseWriter, r *http.Request) {
	siteHeaders(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	photoID := strings.TrimSuffix(r.PathValue("photoID"), ".jpg")
	b, ok := h.service.Photo(r.PathValue("slug"), photoID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (h *Handler) render(w http.ResponseWriter, content templates.SiteContent) {
	page, err := templates.RenderString(content)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", siteCSP)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(page))
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request, site Site) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !h.sameRSVPOrigin(origin) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if fetch := r.Header.Get("Sec-Fetch-Site"); fetch != "" && fetch != "same-origin" && fetch != "none" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// A bearer cookie must never authorize a cross-origin form submission,
	// including older browsers without fetch metadata or an Origin header.
	if rsvpCookie(r) != "" && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.PostForm.Get("rsvp_reset") == "1" {
		h.resetRSVPCookie(w, r, site)
		return
	}
	if r.PostForm.Get("website") != "" {
		thankYou(w)
		return
	}
	if !h.allow("client:"+site.Slug+":"+httpx.ClientIP(r), 15) || !h.allow(site.Slug, 30) {
		w.Header().Set("Retry-After", "120")
		h.statusPage(w, http.StatusTooManyRequests, "Попробуйте позже", "Слишком много ответов за этот час. Попробуйте чуть позже.")
		return
	}
	if site.Content.Kind == templates.Meetup {
		h.submitMeetup(w, r, site)
		return
	}
	name, answer, wish := strings.TrimSpace(r.PostForm.Get("name")), r.PostForm.Get("answer"), r.PostForm.Get("wish")
	guests, err := strconv.Atoi(r.PostForm.Get("guests"))
	if name == "" || utf8.RuneCountInString(name) > 80 || (answer != "yes" && answer != "maybe" && answer != "no") || err != nil || guests < 1 || guests > 20 || utf8.RuneCountInString(wish) > 600 {
		http.Error(w, "проверьте ответ", http.StatusBadRequest)
		return
	}
	_, saved, token, expires, err := h.service.store.saveRSVP(site.Slug, RSVP{Name: clip(name, 80), Answer: answer, Guests: guests, Wish: clip(wish, 600)}, rsvpCookie(r))
	if IsNotFound(err) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, ErrRSVPFull) {
		if full, send, markErr := h.service.MarkRSVPFullNotified(site.Slug); markErr == nil && send && h.notify != nil {
			h.notify(r.Context(), full.Owner, "На сайте достигнут лимит: 500 RSVP. Новые ответы больше не принимаются.")
		}
		h.statusPage(w, http.StatusConflict, "Приём ответов закрыт", "Организаторы уже получили максимум ответов.")
		return
	}
	if err != nil {
		http.Error(w, "не удалось сохранить ответ", http.StatusInternalServerError)
		return
	}
	setRSVPCookie(w, site.Slug, token, expires)
	h.notifyRSVP(r.Context(), site, saved)
	thankYou(w)
}

// allow applies a token bucket per opaque key; the caller supplies separate
// per-client, per-site and per-device keys and limits.
func (h *Handler) allow(key string, limit float64) bool {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, bucket := range h.hits {
		if now.Sub(bucket.last) >= 2*time.Hour {
			delete(h.hits, k)
		}
	}
	bucket := h.hits[key]
	if bucket.last.IsZero() {
		h.hits[key] = rateBucket{tokens: limit - 1, last: now}
		return true
	}
	bucket.tokens = min(limit, bucket.tokens+now.Sub(bucket.last).Hours()*limit)
	bucket.last = now
	if bucket.tokens < 1 {
		h.hits[key] = bucket
		return false
	}
	bucket.tokens--
	h.hits[key] = bucket
	return true
}

func (h *Handler) notifyRSVP(ctx context.Context, site Site, saved RSVP) {
	if h.notify == nil {
		return
	}
	now, sendNow := h.now(), false
	h.mu.Lock()
	window := h.notices[site.Slug]
	if window.start.IsZero() || now.Sub(window.start) >= 10*time.Minute {
		if window.timer != nil {
			window.timer.Stop()
		}
		window = noticeWindow{start: now}
	}
	if window.first < 5 {
		window.first++
		sendNow = true
	} else {
		window.extra++
		if window.timer == nil {
			delay := time.Until(window.start.Add(10 * time.Minute))
			if delay < 0 {
				delay = 0
			}
			window.timer = time.AfterFunc(delay, func() { h.flushRSVPNotice(site.Slug, site.Owner) })
		}
	}
	h.notices[site.Slug] = window
	h.mu.Unlock()
	if sendNow {
		h.notify(ctx, site.Owner, rsvpNotification(saved))
	}
}

func (h *Handler) flushRSVPNotice(slug, owner string) {
	h.mu.Lock()
	window, ok := h.notices[slug]
	if !ok || window.extra == 0 {
		h.mu.Unlock()
		return
	}
	extra := window.extra
	delete(h.notices, slug)
	h.mu.Unlock()
	yes, maybe, no := h.service.RSVPCounts(slug)
	h.notify(context.Background(), owner, fmt.Sprintf("Ещё %d ответов, итого: да %d / может %d / нет %d", extra, yes, maybe, no))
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

func messageText(s string) string {
	return strings.NewReplacer("[", "［", "]", "］", "(", "（", ")", "）", "*", "＊", "_", "＿", "`", "｀", "#", "＃").Replace(s)
}

func siteHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (h *Handler) statusPage(w http.ResponseWriter, status int, title, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"ru\"><meta charset=\"utf-8\"><title>%s</title><body><h1>%s</h1><p>%s</p></body></html>", html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}

func thankYou(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "<!doctype html><html lang=\"ru\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Спасибо</title><body style=\"font-family:system-ui,sans-serif;max-width:34rem;margin:12vh auto;padding:0 1.5rem;text-align:center\"><h1>Спасибо за ответ</h1><p>Организаторы получат его.</p></body></html>")
}

func EscapeRSVPText(s string) string { return html.EscapeString(s) }
