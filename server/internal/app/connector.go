package app

import (
	"context"
	"html"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/ogimage"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/web"
)

// githubScopeNote is trusted HTML (a fixed, translated catalog entry, never
// user input) embedded verbatim in the OAuth preview page.
func githubScopeNote(lang string) template.HTML {
	return template.HTML(i18n.T(lang, "connector.github_scope_note"))
}

// connectorLang is for the handful of branches below reached before an
// owner is resolved (bad/missing link token, feature disabled) — the
// visiting browser's own Accept-Language, same fallback /privacy and other
// anonymous pages use (internal/i18n.FromAcceptLanguage).
func connectorLang(r *http.Request) string {
	return i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// handleConnectorForm keeps bearer tokens out of chat history and model input.
// The one-time token is consumed only on POST, so a user may safely view the form first.
func (a *app) handleConnectorForm(w http.ResponseWriter, r *http.Request) {
	if a.connectors == nil || a.connectorLinks == nil {
		web.WriteHTML(w, 404, connectorLang(r), i18n.T(connectorLang(r), "connector.unavailable_title"), i18n.T(connectorLang(r), "connector.unavailable_body"))
		return
	}
	if r.Method == http.MethodGet {
		lang := connectorLang(r)
		web.WriteHTML(w, 200, lang, i18n.T(lang, "connector.form_title"), i18n.T(lang, "connector.form_body"))
		return
	}
	if e := r.ParseForm(); e != nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 400, lang, i18n.T(lang, "connector.form_read_error_title"), i18n.T(lang, "connector.form_read_error_body"))
		return
	}
	owner, e := a.connectorLinks.Consume(r.PathValue("token"))
	if e != nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 400, lang, i18n.T(lang, "connector.link_invalid_title"), i18n.T(lang, "connector.link_invalid_body"))
		return
	}
	lang := a.userLang(owner)
	name := strings.TrimSpace(r.FormValue("name"))
	raw := strings.TrimSpace(r.FormValue("url"))
	token := strings.TrimSpace(r.FormValue("token"))
	auth := "none"
	if token != "" {
		auth = "bearer"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	e = connector.SafeURL(ctx, raw)
	var tools []mcp.Tool
	if e == nil {
		_, tools, e = mcp.Connect(ctx, name, raw, token)
	}
	if e == nil {
		_, e = a.connectors.Add(ctx, connector.Connector{Owner: owner, Name: name, URL: raw, Auth: auth, Token: token, Tools: tools})
	}
	if e != nil {
		web.WriteHTML(w, 400, lang, i18n.T(lang, "connector.connect_failed_title"), i18n.T(lang, "connector.connect_failed_body", html.EscapeString(e.Error())))
		return
	}
	web.WriteHTML(w, 200, lang, i18n.T(lang, "connector.connected_title"), i18n.T(lang, "connector.connected_body", html.EscapeString(name)))
}

func (a *app) handleConnectorOAuthCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	if a.connectorOAuth == nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 404, lang, i18n.T(lang, "connector.unavailable_title"), i18n.T(lang, "connector.unavailable_body"))
		return
	}
	x, err := a.connectorOAuth.Callback(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), oauthBindingCookie(r, "mcp"))
	clearOAuthBindingCookie(w, "mcp")
	if err != nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 400, lang, i18n.T(lang, "connector.connect_failed_title"), "<p>"+html.EscapeString(err.Error())+"</p>")
		return
	}
	lang := a.userLang(x.Owner)
	text := i18n.T(lang, "connector.connected_notice", x.Name)
	if err := d.out.Send(r.Context(), x.Owner, text); err != nil {
		a.log.Warn("connector: send connected notice", "owner", x.Owner, "err", err)
	} else {
		_ = a.store.AppendHistory(x.Owner, store.Turn{Role: "assistant", Text: text, At: a.now()})
	}
	web.WriteHTML(w, 200, lang, i18n.T(lang, "connector.connected_title"), i18n.T(lang, "connector.oauth_connected_body", html.EscapeString(x.Name)))
}

func (a *app) handleGitHubOAuthCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	if a.githubOAuth == nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 404, lang, i18n.T(lang, "connector.github_unavailable_title"), i18n.T(lang, "connector.github_unavailable_body"))
		return
	}
	x, err := a.githubOAuth.Callback(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), oauthBindingCookie(r, "github"))
	clearOAuthBindingCookie(w, "github")
	if err != nil {
		lang := connectorLang(r)
		web.WriteHTML(w, 400, lang, i18n.T(lang, "connector.github_connect_failed_title"), "<p>"+html.EscapeString(err.Error())+"</p>")
		return
	}
	lang := a.userLang(x.Owner)
	text := i18n.T(lang, "connector.github_connected_notice")
	_ = d.out.Send(r.Context(), x.Owner, text)
	_ = a.store.AppendHistory(x.Owner, store.Turn{Role: "assistant", Text: text, At: a.now()})
	web.WriteHTML(w, 200, lang, i18n.T(lang, "connector.github_connected_title"), i18n.T(lang, "connector.github_connected_body"))
}

// handleConnectorOAuthStart renders an OG-tagged preview page instead of
// redirecting straight to the provider: iMessage/Telegram/WhatsApp build
// their chat link preview from a GET on the link Ziz sends, so that GET must
// see Ziz's own title/image, not the provider's. StartAuthorization is a
// read-only lookup (see internal/connector.OAuth) — repeating this GET, as a
// preview fetcher does, never spends the one-time pending auth; only
// Callback does. The visible button and meta refresh continue to
// /oauth/<provider>/go/<state>, not straight to the provider, because that
// step must also set the HttpOnly binding cookie Callback checks.
func (a *app) handleConnectorOAuthStart(w http.ResponseWriter, r *http.Request, oauth *connector.OAuth, provider string) {
	_, _, owner, name, ok := oauth.StartAuthorization(r.PathValue("state"))
	if !ok {
		lang := connectorLang(r)
		web.WriteHTML(w, http.StatusNotFound, lang, i18n.T(lang, "connector.link_expired_title"), i18n.T(lang, "connector.link_expired_body"))
		return
	}
	lang := a.userLang(owner)
	displayName, image, note := name, "mcp", template.HTML("")
	if provider == "github" {
		displayName, image, note = "GitHub", "github", githubScopeNote(lang)
	}
	web.WritePreview(w, web.Preview{
		Lang:        lang,
		Title:       i18n.T(lang, "connector.oauth_preview_title", displayName),
		Description: i18n.T(lang, "connector.oauth_preview_description", maskedOwner(owner), displayName),
		ImageURL:    a.web.URL("/og/" + image + ".png"),
		ImageWidth:  ogimage.Width,
		ImageHeight: ogimage.Height,
		ButtonLabel: i18n.T(lang, "connector.oauth_preview_button", displayName),
		TargetURL:   a.web.URL("/oauth/" + provider + "/go/" + r.PathValue("state")),
		Note:        note,
	})
}

// handleConnectorOAuthGo is the one step that actually leaves Ziz: it sets
// the binding cookie Callback verifies and 302s to the provider's real
// authorization URL. Reached only via the start page's button or its meta
// refresh — never linked anywhere a preview fetcher would see it.
func (a *app) handleConnectorOAuthGo(w http.ResponseWriter, r *http.Request, oauth *connector.OAuth, provider string) {
	authorizationURL, binding, _, _, ok := oauth.StartAuthorization(r.PathValue("state"))
	if !ok {
		lang := connectorLang(r)
		web.WriteHTML(w, http.StatusNotFound, lang, i18n.T(lang, "connector.link_expired_title"), i18n.T(lang, "connector.link_expired_body"))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthBindingCookieName(provider),
		Value:    binding,
		Path:     "/oauth/" + provider + "/callback",
		MaxAge:   int((10 * time.Minute).Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, authorizationURL, http.StatusFound)
}

func oauthBindingCookieName(provider string) string { return "ziz_oauth_" + provider }

func oauthBindingCookie(r *http.Request, provider string) string {
	cookie, err := r.Cookie(oauthBindingCookieName(provider))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func clearOAuthBindingCookie(w http.ResponseWriter, provider string) {
	http.SetCookie(w, &http.Cookie{Name: oauthBindingCookieName(provider), Value: "", Path: "/oauth/" + provider + "/callback", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func maskedOwner(owner string) string {
	if i := strings.IndexByte(owner, ':'); i >= 0 {
		return owner[:i+1] + "••••"
	}
	return "••••"
}
