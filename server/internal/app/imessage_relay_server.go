package app

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/imessage"
)

// startIMessageRelay exposes the authenticated relay on its own Tailscale
// address. It must never share the unauthenticated local HTTP panel.
func (a *app) startIMessageRelay(ctx context.Context, d *dispatcher, r router, groups *groupManager, wg *sync.WaitGroup) {
	if r.relay == nil {
		return
	}
	r.relay.SetIncoming(func(_ context.Context, message imessage.Message) {
		a.routeIMessageRelay(d, r, groups, message)
	})
	srv := &http.Server{Addr: a.cfg.IMessageAddr, Handler: r.relay.Handler(), ReadHeaderTimeout: 10 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			a.log.Info("imessage relay listening", "addr", a.cfg.IMessageAddr)
			err := srv.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				return
			}
			a.log.Warn("imessage relay listen failed, retrying", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(15 * time.Second):
			}
		}
	}()
	a.startIMessageRelayAlerts(ctx, r, r.relay, wg)
	context.AfterFunc(ctx, func() { _ = srv.Close() })
}

// routeIMessageRelay uses the same privacy gates as every other messenger:
// personal traffic must pass the allow-list, group traffic reaches Ziz only
// for a direct "Ziz," mention or a reply to one of its bubbles.
func (a *app) routeIMessageRelay(d *dispatcher, r router, groups *groupManager, m imessage.Message) {
	if m.IsGroup {
		if groups != nil && a.cfg.IMessageGroups {
			groups.Incoming(group.Message{
				Channel: "imessage", GroupID: "img:" + m.GroupID,
				Author: group.Author{ID: config.NormalizeHandle(m.Handle), Name: m.Handle},
				Text:   m.Text, At: m.At, AddressedToZiz: imessageStartsWithZiz(m.Text),
				ReplyToZiz: m.ReplyToZiz, QuotedText: m.QuotedText, ReplyTo: m.GUID,
				Image: m.Image, ImageMIME: m.ImageMIME,
			})
		}
		return
	}
	handle := config.NormalizeHandle(m.Handle)
	switch {
	case m.ImageMIME != "" && len(m.Image) == 0:
		_ = r.Send(d.ctx, handle, i18n.T(a.userLang(handle), "imessage.photo_fetch_failed"))
		return
	case len(m.Image) > 0 && unsupportedPhotoMIME(m.ImageMIME):
		// The relay can carry metadata for a failed HEIC conversion, but raw
		// formats this server cannot decode never reach the vision model.
		_ = r.Send(d.ctx, handle, i18n.T(a.userLang(handle), "imessage.unsupported_format"))
		return
	case len(m.Image) > 0:
		a.detectLang(handle, m.Text)
		a.incomingPhoto(d, r, handle, m.Image, m.ImageMIME, m.Text)
	case m.Text != "":
		a.detectLang(handle, m.Text)
		a.incoming(d, r, handle, a.withDocumentReplyContext(m.Text, m.QuotedText))
	default:
		a.log.Info("imessage: skipped non-text message", "from", handle)
	}
}
