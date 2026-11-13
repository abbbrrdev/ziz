package app

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/group"
)

// photoReceiver is deliberately narrow: the media adapters and normal chat
// dispatcher know nothing about image classification or extracted content.
// Implementations must keep image bytes in memory only.
type photoReceiver interface {
	Incoming(context.Context, string, []byte, string, string)
	IncomingGroup(context.Context, group.Message)
	HandlePersonal(context.Context, string, string) bool
	HandleGroup(context.Context, group.Message) bool
}

func (a *app) incomingPhoto(d *dispatcher, r router, handle string, image []byte, mime, caption string, identities ...string) {
	if !a.allowed(d, r, handle, identities) {
		return
	}
	// Every personal upload stays available to the sites feature for a day.
	// A site-like caption is forwarded with its opaque id right away; an
	// uncaptioned upload can be claimed later by “добавь фото в приглашение”.
	if a.sites != nil {
		id, err := a.sites.RememberPhoto(handle, image, mime)
		if err != nil {
			_ = r.Send(d.ctx, handle, "Не смог сохранить фото для сайта: "+err.Error()+".")
		} else if looksLikeSitePhoto(caption) {
			a.incoming(d, r, handle, strings.TrimSpace(caption)+"\n[Фото для мини-сайта: "+id+"]", identities...)
			return
		}
	}
	if a.photos == nil {
		return
	}
	a.photos.Incoming(d.ctx, handle, image, mime, caption)
}
