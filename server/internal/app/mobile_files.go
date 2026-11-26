package app

import (
	"net/http"

	"github.com/rauan/ziz/internal/i18n"
)

// handleMobileFile serves a photo, sticker or generated document for one
// hour after it was captured for a mobile reply — see mobileapi.FileStore.
// The token itself is the credential (unguessable, time-limited), so this
// route needs no bearer token, matching mobile/src/api/http.ts's plain
// <Image source={{uri}}> / download-link usage.
func (a *app) handleMobileFile(w http.ResponseWriter, r *http.Request) {
	data, mime, filename, ok := a.mobile.files.Get(r.PathValue("token"))
	if !ok {
		writeMobileError(w, http.StatusNotFound, i18n.T(i18n.FromAcceptLanguage(r.Header.Get("Accept-Language")), "mobile.file_link_expired"))
		return
	}
	w.Header().Set("Content-Type", mime)
	if filename != "" && filename != "photo.jpg" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}
