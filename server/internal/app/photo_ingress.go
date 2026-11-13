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
	// A caption asking for a site uses the same trusted messenger media path as
	// ordinary photo handling, but keeps the re-encoded bytes private until a
	// site tool claims its opaque photo id.
	if a.sites != nil && looksLikeSitePhoto(caption) {
		id, err := a.sites.RememberPhoto(handle, image, mime)
		if err != nil {
			_ = r.Send(d.ctx, handle, "Не смог сохранить фото для сайта: "+err.Error()+".")
			return
		}
		a.incoming(d, r, handle, strings.TrimSpace(caption)+"\n[Фото для мини-сайта: "+id+"]", identities...)
		return
	}
	if a.photos == nil {
		return
	}
	a.photos.Incoming(d.ctx, handle, image, mime, caption)
}
