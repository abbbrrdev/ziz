package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/ogimage"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/web"
)

// handleICSFeed serves the built-in calendar's secret subscription link
// (ZIZ_PUBLIC_URL/cal/<token>.ics). Unknown tokens 404 — no other auth here,
// same trust model as any calendar subscription URL.
func (a *app) handleICSFeed(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(r.PathValue("file"), ".ics")
	handle, ok := a.calendar.ResolveToken(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = w.Write([]byte(a.calendar.Feed(handle)))
}

// handleGoogleStart renders a safe preview; only a user POST to /go spends the link.
func (a *app) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	_, ok := a.google.ResolveStart(r.PathValue("state"))
	if !ok {
		lang := connectorLang(r)
		web.WriteHTML(w, http.StatusNotFound, lang, i18n.T(lang, "connector.link_expired_title"), i18n.T(lang, "connector.link_expired_body"))
		return
	}
	lang := connectorLang(r)
	web.WritePreview(w, web.Preview{
		Lang:           lang,
		Title:          i18n.T(lang, "connector.oauth_preview_title", "Google"),
		Description:    i18n.T(lang, "google.oauth_preview_description"),
		ImageURL:       a.web.URL("/og/google.png"),
		ImageWidth:     ogimage.Width,
		ImageHeight:    ogimage.Height,
		ButtonLabel:    i18n.T(lang, "connector.oauth_preview_button", "Google"),
		TargetURL:      a.web.URL("/oauth/google/go/" + r.PathValue("state")),
		FormPost:       true,
		NoAutoRedirect: true,
	})
}

func (a *app) handleGoogleGo(w http.ResponseWriter, r *http.Request) {
	state := r.PathValue("state")
	authURL, binding, ok := a.google.BeginAuthorization(state)
	if !ok {
		lang := connectorLang(r)
		web.WriteHTML(w, http.StatusNotFound, lang, i18n.T(lang, "connector.link_expired_title"), i18n.T(lang, "connector.link_expired_body"))
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthBindingCookieName("google", state), Value: binding, Path: "/oauth/google/callback", MaxAge: int((10 * time.Minute).Seconds()), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (a *app) handleGoogleCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	q := r.URL.Query()
	if q.Get("error") != "" {
		web.WriteMessage(w, http.StatusOK, "ru", "Не получилось подключить Google", "Google не завершил подключение. Можешь закрыть эту страницу и попробовать ещё раз в чате.")
		return
	}
	reconnect := a.google.ReconnectPending(q.Get("state"))
	handle, scopes, err := a.google.Callback(r.Context(), q.Get("code"), q.Get("state"), oauthBindingCookie(r, "google", q.Get("state")))
	clearOAuthBindingCookie(w, "google", q.Get("state"))
	if err != nil {
		a.log.Warn("google oauth callback failed")
		web.WriteMessage(w, http.StatusBadRequest, "ru", "Не получилось подключить Google", "Не удалось завершить подключение. Вернись в чат с Ziz и попробуй снова.")
		return
	}
	service := "Google"
	switch {
	case slices.Contains(scopes, google.ScopeGmailReadonly):
		service = "Gmail"
	case slices.Contains(scopes, google.ScopeCalendarEvents):
		service = "Google Calendar"
	case slices.Contains(scopes, google.ScopeTasks):
		service = "Google Tasks"
	case slices.Contains(scopes, google.ScopeClassroomCourseWorkMe):
		service = "Google Classroom"
	}
	if err := a.notifyOAuthConnected(r.Context(), d, handle, "google", service); err != nil {
		lang := a.userLang(handle)
		web.WriteMessage(w, http.StatusServiceUnavailable, lang, i18n.T(lang, "oauth.notice_failed_title"), i18n.T(lang, "oauth.notice_failed_body"))
		return
	}
	if reconnect {
		a.finishGoogleReconnect(r.Context(), d, handle, scopes)
		lang := a.userLang(handle)
		web.WriteHTML(w, http.StatusOK, lang, i18n.T(lang, "google.oauth_connected_title"), i18n.T(lang, "google.oauth_reconnected_body"))
		return
	}

	// Each connect_* tool requests exactly one product's scopes, so exactly
	// one branch below matches — this is how the shared /oauth/google/*
	// endpoints know which confirmation to send back.
	switch {
	case slices.Contains(scopes, google.ScopeGmailReadonly):
		a.finishMailConnect(r.Context(), d, handle)
	case slices.Contains(scopes, google.ScopeCalendarEvents):
		a.log.Info("calendar connected", "handle", handle)
		d.dispatchSystem(handle, handle, "[Google Calendar подключён. Коротко подтверди человеку.]")
	case slices.Contains(scopes, google.ScopeTasks):
		a.log.Info("tasks connected", "handle", handle)
		d.dispatchSystem(handle, handle, "[Google Задачи подключены. Коротко подтверди человеку.]")
	case slices.Contains(scopes, google.ScopeClassroomCourseWorkMe):
		a.log.Info("classroom connected", "handle", handle)
		d.dispatchSystem(handle, handle, "[Google Classroom подключён. Коротко подтверди человеку, что теперь можешь показывать задания и дедлайны.]")
	}
	lang := a.userLang(handle)
	web.WriteHTML(w, http.StatusOK, lang, i18n.T(lang, "google.oauth_connected_title"), i18n.T(lang, "google.oauth_connected_body"))
}

// finishMailConnect seeds the mail-polling cursor so the person isn't
// flooded with old mail, then confirms the connection in chat.
func (a *app) finishMailConnect(ctx context.Context, d *dispatcher, handle string) {
	addr := "аккаунт Google"
	if token, err := a.google.Token(ctx, handle); err == nil {
		if hid, email, err := a.mail.Profile(ctx, token); err == nil {
			_ = a.mailWatch.Seed(handle, hid)
			if email != "" {
				_ = a.google.SetEmail(handle, email)
				addr = email
			}
		} else {
			a.log.Warn("mail: profile after connect", "handle", handle, "err", err)
		}
	}
	if err := a.store.SetMailNotify(handle, true); err != nil {
		a.log.Warn("mail: set notify", "handle", handle, "err", err)
	}
	a.log.Info("mail connected", "handle", handle)
	d.dispatchSystem(handle, handle, fmt.Sprintf("[Почта подключена: %s. Коротко подтверди человеку и скажи, что будешь присылать важные письма "+
		"(можно выключить фразой).]", addr))
}

// watchMail polls every connected mailbox for new mail and tells the person
// about the important ones (internal/mail.Candidate filters for free, then
// one short model call per candidate — agent.JudgeEmail), respecting the
// daily notification limit and the 22:00–09:00 quiet hours.
func (a *app) watchMail(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(a.cfg.MailPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, handle := range a.google.Handles() {
			a.pollMail(ctx, d, handle)
		}
	}
}

func (a *app) pollMail(ctx context.Context, d *dispatcher, handle string) {
	u := a.store.User(handle, 0)
	hasEmailRecipe := false
	if a.recipes != nil {
		for _, r := range a.recipes.List(handle) {
			if r.Enabled && r.Trigger.Kind == "event" && r.Trigger.Event == "new_email" {
				hasEmailRecipe = true
				break
			}
		}
	}
	if !u.MailNotify && !hasEmailRecipe {
		return
	}
	now := a.now().In(a.cfg.Location)
	if mail.QuietHours(now) {
		return
	}
	token, err := a.google.Token(ctx, handle)
	if err != nil {
		a.log.Warn("mail: token", "handle", handle, "err", err)
		return
	}
	since := a.mailWatch.HistoryID(handle)
	if since == "" { // not seeded yet (shouldn't happen after a successful connect) — seed and wait for the next tick
		if hid, _, err := a.mail.Profile(ctx, token); err == nil {
			_ = a.mailWatch.Seed(handle, hid)
		}
		return
	}
	ids, newHistoryID, err := a.mail.History(ctx, token, since)
	if err != nil {
		a.log.Warn("mail: history", "handle", handle, "err", err)
		return
	}
	today := now.Format(time.DateOnly)
	for _, id := range ids {
		full, err := a.mail.Get(ctx, token, id)
		if err != nil {
			a.log.Warn("mail: get", "handle", handle, "id", id, "err", err)
			continue
		}
		if !mail.Candidate(full.Message) {
			continue
		}
		// Event recipes see incoming mail regardless of whether it is judged
		// important enough for the ordinary proactive mail notification.
		a.triggerRecipes(ctx, d, handle, "new_email", full.From, full.Subject+"\n"+full.Snippet)
		if !u.MailNotify || !a.mailWatch.Allow(handle, today, a.cfg.MailNotifyLimit) {
			continue
		}
		important, reason, err := a.agent.JudgeEmail(usage.With(ctx, handle, usage.FeatureMail), full.From, full.Subject, full.Snippet)
		if err != nil {
			a.log.Warn("mail: judge", "handle", handle, "id", id, "err", err)
			continue
		}
		if !important {
			continue
		}
		if err := a.mailWatch.MarkNotified(handle, today); err != nil {
			a.log.Warn("mail: mark notified", "handle", handle, "err", err)
		}
		a.log.Info("mail: important message", "handle", handle, "from", full.From, "subject", full.Subject)
		d.dispatchSystem(handle, handle, fmt.Sprintf("[Пришло письмо от %s: «%s» — %s. Спроси, нужно ли ответить "+
			"(email_read %s — подробнее, email_draft_reply — ответ).]", full.From, full.Subject, reason, full.ID))
	}
	if newHistoryID != "" {
		if err := a.mailWatch.Advance(handle, newHistoryID); err != nil {
			a.log.Warn("mail: advance", "handle", handle, "err", err)
		}
	}
}
