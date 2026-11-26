package app

import (
	"net/http"

	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/i18n"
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
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", helperPageCSP)
	w.Header().Set("Cache-Control", "no-store")
	if slug == "" {
		a.writeHelperGone(w, r)
		return
	}
	h, ok := a.helpers.FindBySlug(slug)
	if !ok {
		a.writeHelperGone(w, r)
		return
	}
	w.WriteHeader(http.StatusOK)
	// cfg.PublicURL directly, not a.web.URL — same as helperManager.URL,
	// since nothing here needs a.web's routing, just the public host.
	imageURL := a.cfg.PublicURL + "/og/" + helpers.OGImageName(h.Kind)
	lang := a.userLang(h.Owner)
	if err := helpers.RenderProgressPage(w, h, a.now(), imageURL, lang); err != nil {
		a.log.Warn("helpers: render progress page", "slug", slug, "err", err)
	}
}

// writeHelperGone is the pretty 404 for an unknown or deleted /h/<slug> —
// "наш стиль", not a bare "404 page not found" (see internal/sites for the
// mini-site equivalent, internal/helpers.RenderDeletedPage for the markup).
// There's no owner to read a Lang from (the slug didn't resolve to
// anything) — guess from the browser's own Accept-Language instead.
func (a *app) writeHelperGone(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	lang := i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
	if err := helpers.RenderDeletedPage(w, lang); err != nil {
		a.log.Warn("helpers: render deleted page", "err", err)
	}
}
