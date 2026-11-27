package sites

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const rsvpCookieName = "ziz_rsvp"
const rsvpEditTTL = 365 * 24 * time.Hour

type rsvpEditGrant struct {
	Hash      string    `json:"hash"`
	ExpiresAt time.Time `json:"expires_at"`
}

func validRSVPToken(token string) bool {
	b, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(b) == 24 && base64.RawURLEncoding.EncodeToString(b) == token
}
func rsvpHash(slug, token string) string {
	hash := sha256.Sum256([]byte(slug + "\x00" + token))
	return hex.EncodeToString(hash[:])
}
func rsvpCookie(r *http.Request) string {
	c, err := r.Cookie(rsvpCookieName)
	if err != nil || !validRSVPToken(c.Value) {
		return ""
	}
	return c.Value
}
func setRSVPCookie(w http.ResponseWriter, slug, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: rsvpCookieName, Value: token, Path: "/i/" + slug, Expires: expires, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// Reset is a same-origin POST, so a third party cannot silently clear a
// visitor's edit cookie. A new guest then obtains a fresh token on submit.
func (h *Handler) sameRSVPOrigin(raw string) bool {
	origin, err := url.Parse(raw)
	expected, expectedErr := url.Parse(h.service.publicURL)
	return err == nil && expectedErr == nil && origin.Scheme != "" && origin.Scheme == expected.Scheme && strings.EqualFold(origin.Host, expected.Host) && origin.User == nil && origin.Path == "" && origin.RawQuery == "" && origin.Fragment == ""
}

func (h *Handler) resetRSVPCookie(w http.ResponseWriter, r *http.Request, site Site) {
	if !h.sameRSVPOrigin(r.Header.Get("Origin")) && !(r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == "same-origin") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: rsvpCookieName, Value: "", Path: "/i/" + site.Slug, MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/i/"+site.Slug+"#rsvp", http.StatusSeeOther)
}

// saveRSVP treats only a live server-issued cookie as ownership. The digest is
// bound to both slug and RSVP id inside the same atomic store snapshot.
func (s *Store) saveRSVP(slug string, reply RSVP, token string) (Site, RSVP, string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published || !s.disk.Sites[i].Content.RSVP || (!s.disk.Sites[i].ExpiresAt.IsZero() && !s.now().Before(s.disk.Sites[i].ExpiresAt)) {
		return Site{}, RSVP{}, "", time.Time{}, ErrNotFound
	}
	if err := validateRSVP(reply, s.disk.Sites[i].Content); err != nil {
		return Site{}, RSVP{}, "", time.Time{}, err
	}
	reply.Name, reply.Wish, reply.HostNote = strings.TrimSpace(reply.Name), strings.TrimSpace(reply.Wish), strings.TrimSpace(reply.HostNote)
	reply.Token = "" // never trust or persist legacy localStorage input
	now := s.now().UTC()
	next := cloneDisk(s.disk)
	if validRSVPToken(token) {
		digest := rsvpHash(slug, token)
		for j := range next.RSVPs[slug] {
			previous := next.RSVPs[slug][j]
			grant, ok := next.EditGrants[slug][previous.ID]
			if !ok || !now.Before(grant.ExpiresAt) || subtle.ConstantTimeCompare([]byte(grant.Hash), []byte(digest)) != 1 {
				continue
			}
			reply.ID, reply.CreatedAt = previous.ID, previous.CreatedAt
			next.RSVPs[slug][j] = reply
			if err := s.saveLocked(next); err != nil {
				return Site{}, RSVP{}, "", time.Time{}, err
			}
			s.disk = next
			return cloneSite(next.Sites[i]), reply, token, grant.ExpiresAt, nil
		}
	}
	if len(next.RSVPs[slug]) >= 500 {
		return Site{}, RSVP{}, "", time.Time{}, ErrRSVPFull
	}
	id, err := randomID(12)
	if err != nil {
		return Site{}, RSVP{}, "", time.Time{}, err
	}
	token, err = randomID(24)
	if err != nil {
		return Site{}, RSVP{}, "", time.Time{}, err
	}
	reply.ID, reply.CreatedAt = id, now
	expires := now.Add(rsvpEditTTL)
	if next.EditGrants == nil {
		next.EditGrants = make(map[string]map[string]rsvpEditGrant)
	}
	if next.EditGrants[slug] == nil {
		next.EditGrants[slug] = make(map[string]rsvpEditGrant)
	}
	next.EditGrants[slug][id] = rsvpEditGrant{Hash: rsvpHash(slug, token), ExpiresAt: expires}
	next.RSVPs[slug] = append(next.RSVPs[slug], reply)
	if err := s.saveLocked(next); err != nil {
		return Site{}, RSVP{}, "", time.Time{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), reply, token, expires, nil
}
