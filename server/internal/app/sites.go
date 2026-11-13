package app

import (
	"context"
	"net/http"

	"github.com/rauan/ziz/internal/sites"
)

// registerSitesRoutes keeps public invitation traffic out of serve.go. Sites
// are opt-in: without ZIZ_SITES=on no /i/ route is registered at all.
func (a *app) registerSitesRoutes(r router) {
	if a.sites == nil {
		return
	}
	h := sites.NewHandler(a.sites, func(ctx context.Context, owner, text string) {
		// RSVP content is private: do not log it or send it through a model.
		_ = r.Send(ctx, owner, text)
	})
	a.web.Handle("GET /i/{slug}", h.ServeHTTP)
	a.web.Handle("POST /i/{slug}", h.ServeHTTP)
	a.web.Handle("GET /i/{slug}/qr.svg", h.ServeQR)
}

// keep net/http in this file's imports documented by the handler signature
// expectation at registration sites; compile-time assurance that its handler
// remains usable by the public router.
var _ http.Handler = (*sites.Handler)(nil)
