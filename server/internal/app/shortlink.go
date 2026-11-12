package app

import (
	"errors"
	"net/http"
)

// Shorten implements agent.ShortLinker: find_places uses it to turn a
// place's coordinates into a "📍 На карте" link instead of ever printing
// them as raw numbers (see persona.go).
func (a *app) Shorten(longURL string) (string, error) {
	if a.shortlinks == nil {
		return "", errors.New("shortlinks недоступны")
	}
	id, err := a.shortlinks.Create(longURL)
	if err != nil {
		return "", err
	}
	return a.web.URL("/l/" + id), nil
}

// handleShortlink redirects a short /l/<id> link to the map URL it stands
// for. 404 rather than 400 on a bad/expired id — there's nothing a person
// clicking an old link can do about it either way.
func (a *app) handleShortlink(w http.ResponseWriter, r *http.Request) {
	if a.shortlinks == nil {
		http.NotFound(w, r)
		return
	}
	longURL, ok := a.shortlinks.Resolve(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, longURL, http.StatusFound)
}
