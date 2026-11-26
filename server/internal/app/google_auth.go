package app

import (
	"context"

	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
)

// setGoogleInvalidGrant stops repeated OAuth refresh attempts in google.Service
// and gives the person one short link to restore all previously granted scopes.
func (a *app) setGoogleInvalidGrantHandler(r router) {
	if a.google == nil {
		return
	}
	a.google.SetInvalidGrantHandler(func(ctx context.Context, handle string) {
		a.sendGoogleReauthNotice(ctx, r, handle)
	})
}

func (a *app) sendGoogleReauthNotice(ctx context.Context, r router, handle string) {
	link, err := a.google.Reconnect(handle)
	if err != nil {
		a.log.Warn("google reauth link unavailable", "handle", handle, "err", err)
		return
	}
	if err := r.Send(ctx, handle, i18n.T(a.userLang(handle), "google.reauth_notice", link)); err != nil {
		a.log.Warn("google reauth notice failed", "handle", handle, "err", err)
	}
}

func (a *app) finishGoogleReconnect(ctx context.Context, d *dispatcher, handle string, scopes []string) {
	if containsScope(scopes, google.ScopeGmailReadonly) && a.mail != nil && a.mailWatch != nil {
		if token, err := a.google.Token(ctx, handle); err == nil {
			if historyID, email, err := a.mail.Profile(ctx, token); err == nil {
				_ = a.mailWatch.Seed(handle, historyID)
				if email != "" {
					_ = a.google.SetEmail(handle, email)
				}
			} else {
				a.log.Warn("mail: profile after Google reconnect", "handle", handle, "err", err)
			}
		}
	}
	d.dispatchSystem(handle, handle, "[Доступ к Google восстановлен. Коротко подтверди человеку, что почта, календарь и остальные подключённые сервисы снова доступны.]")
}

func containsScope(scopes []string, want string) bool {
	for _, scope := range scopes {
		if scope == want {
			return true
		}
	}
	return false
}
