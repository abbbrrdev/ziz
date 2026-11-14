package app

import (
	"net/http"

	"github.com/rauan/ziz/internal/helpers"
)

// registerHelperRoutes wires the public, read-only progress page (задача
// 24) — "по образцу /i/<slug>" (internal/sites), but much simpler: one GET
// route, no RSVP, no QR, no photo serving.
func (a *app) registerHelperRoutes() {
	if a.helpers == nil {
		return
	}
	a.web.Handle("GET /h/{slug}", a.handleHelperPage)
}

// helperPageCSP mirrors internal/sites' siteCSP: the page has an inline
// <style> block and no script or form at all, so it can be even stricter.
const helperPageCSP = "default-src 'none'; style-src 'unsafe-inline'; script-src 'none'; base-uri 'none'; frame-ancestors 'none'"

func (a *app) handleHelperPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	slug := r.PathValue("slug")
	if slug == "" {
		http.NotFound(w, r)
		return
	}
	h, ok := a.helpers.FindBySlug(slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", helperPageCSP)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if err := helpers.RenderProgressPage(w, h, a.now()); err != nil {
		a.log.Warn("helpers: render progress page", "slug", slug, "err", err)
	}
}
