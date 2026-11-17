package app

import (
	"net/http"
	"strconv"
)

func (a *app) registerMyDataRoutes() {
	if a.exports == nil {
		return
	}
	a.web.Handle("GET /my-data/{token}", a.handleMyDataArchive)
}

func (a *app) handleMyDataArchive(w http.ResponseWriter, r *http.Request) {
	filename, data, err := a.exports.Get(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", strconv.Quote("attachment; filename="+filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
