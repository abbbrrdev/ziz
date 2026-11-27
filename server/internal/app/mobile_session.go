package app

import (
	"errors"
	"net/http"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
)

func (a *app) handleMobileAuthRotate(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeMobileError(w, http.StatusUnauthorized, i18n.T(a.mobileLang(r), "mobile.session_expired"))
		return
	}
	rotated, err := a.mobile.auth.RotateToken(token)
	if errors.Is(err, mobileapi.ErrSessionInvalid) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeMobileError(w, http.StatusUnauthorized, i18n.T(a.mobileLang(r), "mobile.session_expired"))
		return
	}
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(a.mobileLang(r), "mobile.technical_error_retry"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeMobileJSON(w, http.StatusOK, map[string]string{"token": rotated})
}
