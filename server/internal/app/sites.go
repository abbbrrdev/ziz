package app

import (
	"context"
	"net/http"
	"strconv"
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
// item 11 — never a pasted link). Telegram is the only channel with a photo
// send today (telegram.Client.SendPhoto); WhatsApp and iMessage have no
// equivalent yet, so for those owners the QR silently stays unsent rather
// than falling back to a link, which would defeat the point of this fix.
func sendSiteQR(ctx context.Context, r router, owner string, png []byte) {
	id, ok := strings.CutPrefix(owner, "tg:")
	if !ok || r.tg == nil {
		return
	}
	chatID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return
	}
	_ = r.tg.SendPhoto(ctx, chatID, png, "QR-код вашего сайта")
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
