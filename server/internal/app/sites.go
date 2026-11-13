package app

import (
	"context"
	"net/http"
	"strings"

	"github.com/rauan/ziz/internal/sites"
)

// registerSitesRoutes keeps public invitation traffic out of serve.go. Sites
// are opt-in: without ZIZ_SITES=on no /i/ route is registered at all.
func (a *app) registerSitesRoutes(r router) {
	if a.sites == nil {
		return
	}
	a.sites.SetQRNotify(func(ctx context.Context, owner string, png []byte) {
		sendSiteQR(ctx, r, owner, png)
	})
	a.sites.SetProgressNotify(func(ctx context.Context, owner, text string) {
		_ = r.Send(ctx, owner, text)
	})
	h := sites.NewHandler(a.sites, func(ctx context.Context, owner, text string) {
		// RSVP content is private: do not log it or send it through a model.
		_ = r.Send(ctx, owner, text)
	})
	a.web.Handle("GET /i/{slug}", h.ServeHTTP)
	a.web.Handle("POST /i/{slug}", h.ServeHTTP)
	a.web.Handle("GET /i/{slug}/qr.svg", h.ServeQR)
	// net/http's ServeMux wildcard must be the whole last segment — it cannot
	// carry a literal ".jpg" suffix in the same segment (same constraint as
	// /cal/{file} above); ServePhoto strips the suffix itself instead.
	a.web.Handle("GET /i/{slug}/p/{photoID}", h.ServePhoto)
}

// sendSiteQR delivers the QR as an actual photo message (задача 23 review
// item 11 — never a pasted link). Telegram and the iMessage relay support
// photo delivery; channels without a photo transport still get no link
// fallback, because that would defeat the point of this fix.
func sendSiteQR(ctx context.Context, r router, owner string, png []byte) {
	if strings.HasPrefix(owner, "wa:") {
		return
	}
	_ = r.SendPhoto(ctx, owner, png, "QR-код вашего сайта")
}

// notifySitesRecovered runs only after a channel router exists. The corrupt
// file was already renamed by sites.Open; this is the single operator heads-up.
func (a *app) notifySitesRecovered(ctx context.Context, r router) {
	if !a.sitesRecovered {
		return
	}
	a.sitesRecovered = false
	for handle := range a.cfg.Operators {
		_ = r.Send(ctx, handle, "Файл сайтов повреждён: сохранил его как sites.json.corrupt-<время> и запустил пустое хранилище мини-сайтов.")
	}
}

func looksLikeSitePhoto(caption string) bool {
	caption = strings.ToLower(caption)
	return strings.Contains(caption, "сайт") || strings.Contains(caption, "приглашен") || strings.Contains(caption, "галере")
}

// keep net/http in this file's imports documented by the handler signature
// expectation at registration sites; compile-time assurance that its handler
// remains usable by the public router.
var _ http.Handler = (*sites.Handler)(nil)
