// Package app, mobile_push.go: /v1/mobile/push/register — the mobile app's
// Expo push token, registered after sign-in and removed on sign-out. The
// actual push-on-send logic lives in router.go's pushHook; this file is only
// the HTTP surface, mirroring mobile_skills.go/mobile_files.go.
package app

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
)

func (a *app) handleMobilePushRegister(w http.ResponseWriter, r *http.Request, handle string) {
	lang := a.userLang(handle)
	if a.mobile.push == nil {
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.push_unavailable"))
		return
	}
	var in struct{ Token, Platform string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.message_read_failed"))
		return
	}
	switch err := a.mobile.push.Register(handle, strings.TrimSpace(in.Token), strings.ToLower(strings.TrimSpace(in.Platform))); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case err == mobileapi.ErrEmptyPushToken || err == mobileapi.ErrInvalidPushPlatform:
		writeMobileError(w, http.StatusBadRequest, err.Error())
	default:
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error"))
	}
}

func (a *app) handleMobilePushUnregister(w http.ResponseWriter, r *http.Request, handle string) {
	lang := a.userLang(handle)
	if a.mobile.push == nil {
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.push_unavailable"))
		return
	}
	var in struct{ Token string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.message_read_failed"))
		return
	}
	if _, err := a.mobile.push.Unregister(handle, strings.TrimSpace(in.Token)); err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
