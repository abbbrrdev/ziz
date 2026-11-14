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
	if unsupportedPhotoMIME(mime) {
		_ = r.Send(d.ctx, handle, "Этот формат фото пока не поддерживаю. Пришли JPEG, PNG или GIF; фото с iPhone в HEIC iMessage преобразует сам.")
		return
	}
	if a.photos != nil && strings.TrimSpace(caption) == "" && a.photoPairs != nil {
		text, deliverText, freshText := a.photoPairs.takeText(handle)
		if deliverText != nil {
			if freshText {
				a.processIncomingPhoto(d, r, handle, image, mime, text, identities...)
				return
			}
			deliverText()
		}
		previous := a.photoPairs.hold(handle, func(joinedText string) {
			a.processIncomingPhoto(d, r, handle, image, mime, joinedText, identities...)
		})
		if previous != nil {
			previous("")
		}
		return
	}
	a.processIncomingPhoto(d, r, handle, image, mime, caption, identities...)
}

func (a *app) processIncomingPhoto(d *dispatcher, r router, handle string, image []byte, mime, caption string, identities ...string) {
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
	// A photo while an active meal-tracker mini-helper exists is classified
	// once (never written to disk) and logged straight to its journal —
	// задача 24, see internal/app/helpers_checkin.go. It never reaches the
	// generic ZIZ_PHOTOS classifier below.
	if a.helperMealPhotoCheckIn(d.ctx, r, handle, image, mime, caption) {
		return
	}
	if a.photos == nil {
		return
	}
	a.photos.Incoming(d.ctx, handle, image, mime, caption)
}

func unsupportedPhotoMIME(mime string) bool {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	if mime == "" {
		return false // the decoder makes the final decision when a channel omitted MIME
	}
	switch mime {
	case "image/jpeg", "image/jpg", "image/png", "image/gif":
		return false
	default:
		return true
	}
}
