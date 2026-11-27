package sites

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"unicode/utf8"
)

// submitMeetup is http.go's submit() branch for Kind Meetup (задача 50):
// the shared honeypot and per-slug rate limit already ran in submit() before
// this is called. It reads the checkbox/host fields meetup.html's
// "rsvp-meetup" form posts instead of the usual answer/guests radio+number.
func (h *Handler) submitMeetup(w http.ResponseWriter, r *http.Request, site Site) {
	// The device bucket uses only a server-issued cookie; legacy form tokens
	// never identify a guest and cannot select a rate bucket.
	token := rsvpCookie(r)
	if validRSVPToken(token) && !h.allow("device:"+site.Slug+":"+rsvpHash(site.Slug, token), 10) {
		w.Header().Set("Retry-After", "120")
		h.statusPage(w, http.StatusTooManyRequests, "Попробуйте позже", "Слишком много ответов за этот час. Попробуйте чуть позже.")
		return
	}
	name := clip(r.PostForm.Get("name"), 80)
	options := r.PostForm["options"]
	canHost := r.PostForm.Get("can_host") != ""
	hostNote := clip(r.PostForm.Get("host_note"), 300)
	wish := clip(r.PostForm.Get("wish"), 600)
	if name == "" || utf8.RuneCountInString(name) > 80 || len(options) == 0 || len(options) > len(site.Content.Program) {
		http.Error(w, "проверьте ответ", http.StatusBadRequest)
		return
	}
	for _, id := range options {
		if !hasProgramID(site.Content.Program, id) {
			http.Error(w, "проверьте ответ", http.StatusBadRequest)
			return
		}
	}
	if containsLink(hostNote) || containsLink(wish) {
		http.Error(w, "без ссылок в комментарии", http.StatusBadRequest)
		return
	}
	rsvp := RSVP{Name: name, Options: options, CanHost: canHost, HostNote: hostNote, Wish: wish}
	_, saved, editToken, expires, err := h.service.store.saveRSVP(site.Slug, rsvp, token)
	if IsNotFound(err) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, ErrRSVPFull) {
		if full, send, markErr := h.service.MarkRSVPFullNotified(site.Slug); markErr == nil && send && h.notify != nil {
			h.notify(r.Context(), full.Owner, "На сайте достигнут лимит: 500 ответов. Новые ответы больше не принимаются.")
		}
		h.statusPage(w, http.StatusConflict, "Приём ответов закрыт", "Организатор уже получил максимум ответов.")
		return
	}
	if err != nil {
		http.Error(w, "не удалось сохранить ответ", http.StatusInternalServerError)
		return
	}
	setRSVPCookie(w, site.Slug, editToken, expires)
	h.notifyMeetupRSVP(r.Context(), site, saved)
	thankYou(w)
}

func (h *Handler) notifyMeetupRSVP(ctx context.Context, site Site, saved RSVP) {
	if h.notify == nil {
		return
	}
	h.notify(ctx, site.Owner, meetupRSVPNotification(site, saved))
}

func meetupRSVPNotification(site Site, v RSVP) string {
	labels := make([]string, 0, len(v.Options))
	for _, id := range v.Options {
		for _, opt := range site.Content.Program {
			if opt.ID == id {
				labels = append(labels, opt.Time+" "+opt.Title)
				break
			}
		}
	}
	text := "Новый ответ на встречу:\n" + messageText(v.Name) + " — подходит: " + strconv.Itoa(len(labels)) + " вариант(а)"
	for _, l := range labels {
		text += "\n• " + messageText(l)
	}
	if v.CanHost {
		text += "\nГотов(а) принять у себя"
		if v.HostNote != "" {
			text += ": " + messageText(v.HostNote)
		}
	}
	if v.Wish != "" {
		text += "\nКомментарий: " + messageText(v.Wish)
	}
	return text
}
