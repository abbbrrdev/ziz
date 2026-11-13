package app

import (
	"context"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/ogimage"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/web"
)

const githubScopeNote template.HTML = `<p>GitHub запросит scope <code>repo</code> для приватных репозиториев и <code>read:org</code> для списка репозиториев организации. Если GitHub покажет 404, проверь Client ID: нужен OAuth App, не GitHub App.</p>`

// handleConnectorForm keeps bearer tokens out of chat history and model input.
// The one-time token is consumed only on POST, so a user may safely view the form first.
func (a *app) handleConnectorForm(w http.ResponseWriter, r *http.Request) {
	if a.connectors == nil || a.connectorLinks == nil {
		web.WriteHTML(w, 404, "Подключения недоступны", "<p>Функция не настроена.</p>")
		return
	}
	if r.Method == http.MethodGet {
		web.WriteHTML(w, 200, "Подключить сервис", `<form method="post"><p><label>Название <input name="name" required></label></p><p><label>MCP URL <input name="url" type="url" required placeholder="https://…"></label></p><p><label>Bearer token (если нужен) <input name="token" type="password"></label></p><button>Проверить и подключить</button></form><p>Токен передаётся только серверу Ziz и хранится зашифрованным.</p>`)
		return
	}
	if e := r.ParseForm(); e != nil {
		web.WriteHTML(w, 400, "Ошибка", "<p>Не удалось прочитать форму.</p>")
		return
	}
	owner, e := a.connectorLinks.Consume(r.PathValue("token"))
	if e != nil {
		web.WriteHTML(w, 400, "Ссылка недействительна", "<p>Попросите Ziz выдать новую ссылку.</p>")
		return
	}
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
		web.WriteHTML(w, 400, "Не удалось подключить", `<p>`+html.EscapeString(e.Error())+`</p><p>Проверьте HTTPS URL и доступ сервера.</p>`)
		return
	}
	web.WriteHTML(w, 200, "Сервис подключён", fmt.Sprintf("<p>Подключение %s готово. Вернитесь в чат с Ziz.</p>", html.EscapeString(name)))
}

func (a *app) handleConnectorOAuthCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	if a.connectorOAuth == nil {
		web.WriteHTML(w, 404, "Подключения недоступны", "<p>Функция не настроена.</p>")
		return
	}
	x, err := a.connectorOAuth.Callback(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), oauthBindingCookie(r, "mcp"))
	clearOAuthBindingCookie(w, "mcp")
	if err != nil {
		web.WriteHTML(w, 400, "Не удалось подключить", "<p>"+html.EscapeString(err.Error())+"</p>")
		return
	}
	text := "✅ " + x.Name + " подключён. Теперь могу работать с твоими данными в этом сервисе."
	if err := d.out.Send(r.Context(), x.Owner, text); err != nil {
		a.log.Warn("connector: send connected notice", "owner", x.Owner, "err", err)
	} else {
		_ = a.store.AppendHistory(x.Owner, store.Turn{Role: "assistant", Text: text, At: a.now()})
	}
	web.WriteHTML(w, 200, "Сервис подключён", "<p>"+html.EscapeString(x.Name)+" подключён. Вернитесь в чат с Ziz.</p>")
}

func (a *app) handleGitHubOAuthCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	if a.githubOAuth == nil {
		web.WriteHTML(w, 404, "GitHub недоступен", "<p>OAuth не настроен.</p>")
		return
	}
	x, err := a.githubOAuth.Callback(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), oauthBindingCookie(r, "github"))
	clearOAuthBindingCookie(w, "github")
	if err != nil {
		web.WriteHTML(w, 400, "Не удалось подключить GitHub", "<p>"+html.EscapeString(err.Error())+"</p>")
		return
	}
	text := "✅ GitHub подключён. Теперь могу смотреть твои репозитории, issues и pull requests."
	_ = d.out.Send(r.Context(), x.Owner, text)
	_ = a.store.AppendHistory(x.Owner, store.Turn{Role: "assistant", Text: text, At: a.now()})
	web.WriteHTML(w, 200, "GitHub подключён", "<p>GitHub подключён. Вернитесь в чат с Ziz.</p>")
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
		web.WriteHTML(w, http.StatusNotFound, "Ссылка устарела", "<p>Эта ссылка уже использована или устарела. Вернись в чат к Ziz и попроси новую.</p>")
		return
	}
	displayName, image, note := name, "mcp", template.HTML("")
	if provider == "github" {
		displayName, image, note = "GitHub", "github", githubScopeNote
	}
	web.WritePreview(w, web.Preview{
		Title:       "Подключить " + displayName + " к Ziz",
		Description: "Для аккаунта " + maskedOwner(owner) + ". Продолжая, ты откроешь официальный вход " + displayName + ".",
		ImageURL:    a.web.URL("/og/" + image + ".png"),
		ImageWidth:  ogimage.Width,
		ImageHeight: ogimage.Height,
		ButtonLabel: "Продолжить в " + displayName,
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
		web.WriteHTML(w, http.StatusNotFound, "Ссылка устарела", "<p>Эта ссылка уже использована или устарела. Вернись в чат к Ziz и попроси новую.</p>")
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
