// Package app, router_push.go: the one place router triggers an Expo push
// notification alongside a real (non-captured) send — see
// docs/architecture/mobile-api.md's push section. Split out of router.go
// only to keep that file under internal/lint's line cap; pushHook is still
// router's single new field (see router.go's struct).
package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
)

// pushHook bundles what router needs to fire a push, so router itself only
// gains a single field instead of three. nil unless ZIZ_PUSH=on.
type pushHook struct {
	mgr  *mobileapi.PushManager
	lang func(handle string) string // a.userLang; nil defaults to "ru"
	log  *slog.Logger
}

// pushNotifyTimeout bounds how long a Send call can be held up by Expo
// before giving up — generous enough for a slow network, short enough not
// to stall the dispatcher's one-worker-per-contact loop.
const pushNotifyTimeout = 8 * time.Second

// notify fires after text was actually delivered to a real channel — never
// call this from a captured (mobile app's own request) send. text is the
// message as sent; empty means "always use the generic fallback" (photos,
// documents, voice notes — see mobileapi.PushManager.NotifyOutgoing).
// Failures are logged, never returned: a push hiccup must not look like the
// real send failed to dispatcher.worker, which stops retrying its reply
// loop on a non-nil error.
func (h *pushHook) notify(ctx context.Context, to, text string) {
	if h == nil || h.mgr == nil {
		return
	}
	lang := "ru"
	if h.lang != nil {
		lang = h.lang(to)
	}
	pushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushNotifyTimeout)
	defer cancel()
	if _, err := h.mgr.NotifyOutgoing(pushCtx, to, text, i18n.T(lang, "push.fallback_body")); err != nil && h.log != nil {
		h.log.Warn("push: notify failed", "to", to, "err", err)
	}
}
