package app

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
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
	if !a.allowed(d, r, handle, "", identities) {
		return
	}
	if unsupportedPhotoMIME(mime) {
		_ = r.Send(d.ctx, handle, i18n.T(a.userLang(handle), "photo.unsupported_format"))
		return
	}
	if photos, ok := a.photos.(*photoManager); ok {
		photos.invalidatePhotoProposal(handle)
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
			_ = r.Send(d.ctx, handle, i18n.T(a.userLang(handle), "sites.photo_save_failed", err.Error()))
		} else if looksLikeSitePhoto(caption) {
			a.incoming(d, r, handle, strings.TrimSpace(caption)+"\n[Фото для мини-сайта: "+id+"]", identities...)
			return
		}
	}
	// Every personal upload also stays available to задача 30's pptx
	// "image" layout for 24h (doc_photos lists it by id) — a silent cache,
	// unlike sites' immediate forwarding, since nothing here needs the
	// person to say anything for it to be useful later.
	if a.docStore != nil {
		if _, err := a.docStore.RememberPhoto(handle, image, mime); err != nil {
			a.log.Warn("docs: remember photo", "owner", handle, "err", err)
		}
	}
	// An explicit edit request ("убери фон", "сделай фото для резюме"…)
	// wins over everything below it — задача 38. It runs before the meal
	// tracker so a captioned edit request on a food photo still edits it,
	// rather than getting silently logged as a meal.
	if a.photoEdit != nil && a.photoEdit.MaybeHandle(d.ctx, handle, image, mime, caption) {
		return
	}
	// A photo while an active meal-tracker mini-helper exists is classified
	// once (never written to disk) and logged straight to its journal —
	// задача 24, see internal/app/helpers_checkin.go. It never reaches the
	// generic ZIZ_PHOTOS classifier below.
	if !(a.cfg != nil && a.cfg.PhotoActions && genericPhotoCaption(caption) && a.skillGate(handle, "photo_actions")) && a.helperMealPhotoCheckIn(d.ctx, r, handle, image, mime, caption) {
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
