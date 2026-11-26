// Package app, mobile_http.go: wires internal/mobileapi onto the public web
// server (ZIZ_MOBILE=on) — docs/tasks/48-mobile-api.md / docs/architecture/mobile-api.md.
// Sign-in by code, the shared "ziz" chat (mobile_chat.go), the skills
// catalog (mobile_skills.go) and signed file downloads (mobile_files.go)
// all register here; this file itself holds the routing glue, the CORS/
// bearer-token middleware and auth/start-verify-logout.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/httpx"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
)

// mobileLang is for routes with no resolved handle yet (bad/missing token,
// an unrecognized handle at auth/start) — the mobile app's own
// Accept-Language, same fallback /privacy and other anonymous pages use.
// Once a handle is known, prefer a.userLang(handle) instead: it reflects
// what the person actually typed, not just their OS locale.
func (a *app) mobileLang(r *http.Request) string {
	return i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// mobileState bundles every piece of internal/mobileapi state the app needs
// once ZIZ_MOBILE=on — one field on *app instead of one per store, so other
// files only need a single a.mobile != nil guard.
type mobileState struct {
	auth      *mobileapi.AuthStore
	journal   *mobileapi.Journal
	skills    *mobileapi.SkillsStore
	files     *mobileapi.FileStore
	usernames *mobileapi.UsernameStore
	push      *mobileapi.PushStore   // nil unless ZIZ_PUSH=on
	pushMgr   *mobileapi.PushManager // nil unless ZIZ_PUSH=on; router's push hook calls into this
	router    router                 // set by registerMobileRoutes; needed to send auth codes and translate rich replies
}

// openMobileStores opens internal/mobileapi's persistent state when
// ZIZ_MOBILE=on — called once from setup(), before a router exists, so it
// only handles storage; registerMobileRoutes (called later, from
// registerRoutes) does the HTTP wiring that needs one.
func (a *app) openMobileStores(cfg *config.Config) error {
	if !cfg.Mobile {
		return nil
	}
	auth, err := mobileapi.OpenAuthStore(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("mobile auth: %w", err)
	}
	journal, err := mobileapi.OpenJournal(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("mobile journal: %w", err)
	}
	skills, err := mobileapi.OpenSkillsStore(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("mobile skills: %w", err)
	}
	usernames, err := mobileapi.OpenUsernameStore(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("mobile usernames: %w", err)
	}
	a.mobile = &mobileState{auth: auth, journal: journal, skills: skills, usernames: usernames, files: mobileapi.NewFileStore()}
	// a.skillGate (mobile_skills.go) reads a.mobile itself, but only wire it
	// into the agent once mobile is actually on — see agent.SkillGate.
	// a.agent is nil in tests that build *app by hand without one.
	if a.agent != nil {
		a.agent.SetSkillGate(a.skillGate)
	}
	if cfg.Push {
		push, err := mobileapi.OpenPushStore(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("mobile push: %w", err)
		}
		a.mobile.push = push
		a.mobile.pushMgr = &mobileapi.PushManager{Store: push, Sender: &mobileapi.ExpoClient{}, PerHour: cfg.PushPerHour}
	}
	return nil
}

// registerMobileRoutes mounts /v1/mobile/* on a.web. Called from
// registerRoutes only when a.cfg.Mobile is on (setup already refused to
// start the feature without ZIZ_SECRET_KEY/ZIZ_PUBLIC_URL — see config.Load).
func (a *app) registerMobileRoutes(r router) {
	a.mobile.router = r

	a.web.Handle("OPTIONS /v1/mobile/{path...}", a.mobileCORS(func(http.ResponseWriter, *http.Request) {}))

	a.web.Handle("POST /v1/mobile/auth/start", a.mobileCORS(a.handleMobileAuthStart))
	a.web.Handle("POST /v1/mobile/auth/verify", a.mobileCORS(a.handleMobileAuthVerify))
	a.web.Handle("POST /v1/mobile/auth/logout", a.mobileCORS(a.handleMobileAuthLogout))

	a.web.Handle("GET /v1/mobile/chats", a.mobileAuthed(a.handleMobileChats))
	a.web.Handle("GET /v1/mobile/chats/{id}", a.mobileAuthed(a.handleMobileChat))
	a.web.Handle("GET /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileMessages))
	a.web.Handle("POST /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileSendMessage))
	a.web.Handle("DELETE /v1/mobile/chats/{id}/messages", a.mobileAuthed(a.handleMobileClearMessages))
	a.web.Handle("POST /v1/mobile/chats/{id}/read", a.mobileAuthed(a.handleMobileRead))

	a.web.Handle("GET /v1/mobile/heroes", a.mobileAuthed(a.handleMobileHeroesList))
	a.web.Handle("POST /v1/mobile/heroes", a.mobileAuthed(a.handleMobileHeroesCreate))

	a.web.Handle("GET /v1/mobile/skills", a.mobileAuthed(a.handleMobileSkillsList))
	a.web.Handle("PATCH /v1/mobile/skills/{id}", a.mobileAuthed(a.handleMobileSkillPatch))

	a.web.Handle("POST /v1/mobile/push/register", a.mobileAuthed(a.handleMobilePushRegister))
	a.web.Handle("DELETE /v1/mobile/push/register", a.mobileAuthed(a.handleMobilePushUnregister))

	a.web.Handle("GET /v1/mobile/files/{token}", a.mobileCORS(a.handleMobileFile))

	// TEMPORARY — see handleMobileDebugSiteRedirect's own comment.
	a.web.Handle("POST /v1/mobile/_debug/site_redirect", a.mobileAuthed(a.handleMobileDebugSiteRedirect))
}

// mobileCORS allows the web-preview build's Origin (ZIZ_MOBILE_ORIGINS) and
// answers its preflight; native apps send no Origin header and are
// unaffected either way.
func (a *app) mobileCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(a.cfg.MobileOrigins, origin) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// mobileAuthed requires a valid bearer token and passes the resolved handle on.
func (a *app) mobileAuthed(next func(w http.ResponseWriter, r *http.Request, handle string)) http.HandlerFunc {
	return a.mobileCORS(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeMobileError(w, http.StatusUnauthorized, i18n.T(a.mobileLang(r), "mobile.login_required"))
			return
		}
		handle, ok := a.mobile.auth.Resolve(token)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeMobileError(w, http.StatusUnauthorized, i18n.T(a.mobileLang(r), "mobile.session_expired"))
			return
		}
		next(w, r, handle)
	})
}

func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) || len(h) == len(prefix) {
		return "", false
	}
	return strings.TrimPrefix(h, prefix), true
}

func writeMobileJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, v)
}

func writeMobileError(w http.ResponseWriter, status int, msg string) {
	writeMobileJSON(w, status, map[string]string{"error": msg})
}

// clientIP strips the port from RemoteAddr for the per-IP rate limit. The
// public server sits behind Tailscale, not a reverse proxy that would need
// X-Forwarded-For, so RemoteAddr is the real peer.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// channelForHandle names the channel an already-canonical handle belongs to.
func channelForHandle(handle string) string {
	switch {
	case strings.HasPrefix(handle, "tg:"):
		return "telegram"
	case strings.HasPrefix(handle, "wa:"):
		return "whatsapp"
	default:
		return "imessage"
	}
}

// mobileKnown reports whether handle is someone Ziz actually recognizes —
// any of the four ways a person ends up able to talk to Ziz at all:
// explicitly configured as an operator or on the allow-list, formally
// admitted through onboarding, or simply someone Ziz has a conversation
// history with (store.LastActivity never creates a record for an unknown
// handle, unlike store.User, so a probing lookup never pollutes state.json).
func (a *app) mobileKnown(handle string) bool {
	if _, ok := a.cfg.Operators[handle]; ok {
		return true
	}
	if a.cfg.AllowedHandles[handle] {
		return true
	}
	if _, ok := a.onboarding.User(handle); ok {
		return true
	}
	_, ok := a.store.LastActivity(handle)
	return ok
}

// findHandleByPrefix is mobileKnown's prefix-matching counterpart, for a
// WhatsApp JID ("wa:7701…@s.whatsapp.net") whose device suffix a bare phone
// number can't reconstruct — checked across the same four sources.
func (a *app) findHandleByPrefix(prefix string) (string, bool) {
	for h := range a.cfg.Operators {
		if strings.HasPrefix(h, prefix) {
			return h, true
		}
	}
	for h := range a.cfg.AllowedHandles {
		if strings.HasPrefix(h, prefix) {
			return h, true
		}
	}
	if u, ok := a.onboarding.FindByPrefix(prefix); ok {
		return u.Handle, true
	}
	return a.store.HandleByPrefix(prefix)
}

// resolveMobileHandle finds the canonical handle of a recognized person from
// whatever they typed in Settings — a phone number, a Telegram @username
// (via the table startTelegram builds from incoming messages, not a live
// Bot API lookup, which getChat cannot do for an arbitrary personal user),
// a literal "tg:<id>"/"wa:<jid>", or an iMessage email. channel is ""
// whenever found is false: auth/start must not guess or otherwise imply a
// channel for someone it didn't actually find (never pretend an unknown
// handle is WhatsApp).
func (a *app) resolveMobileHandle(_ context.Context, input string) (handle, channel string, found bool) {
	normalized := config.NormalizeHandle(input)
	switch {
	case normalized == "":
		return "", "", false
	case strings.HasPrefix(normalized, "@"):
		h, ok := a.mobile.usernames.Resolve(normalized)
		if !ok || !a.mobileKnown(h) {
			return "", "", false
		}
		return h, "telegram", true
	case strings.HasPrefix(normalized, "+"):
		return a.resolveMobilePhone(normalized)
	default:
		// "tg:<id>", "wa:<jid>" typed directly, or an iMessage email.
		if !a.mobileKnown(normalized) {
			return "", "", false
		}
		return normalized, channelForHandle(normalized), true
	}
}

// resolveMobilePhone handles the one input shape that can name a person on
// more than one channel at once: iMessage uses the bare number, WhatsApp a
// JID built from it. When both are recognized, the one with the most recent
// conversation wins — docs/tasks/48-mobile-api.md: "отправляй код в канал,
// где был последний диалог".
func (a *app) resolveMobilePhone(normalized string) (handle, channel string, found bool) {
	type candidate struct{ handle, channel string }
	var candidates []candidate
	if a.mobileKnown(normalized) {
		candidates = append(candidates, candidate{normalized, "imessage"})
	}
	if h, ok := a.findHandleByPrefix("wa:" + strings.TrimPrefix(normalized, "+")); ok {
		candidates = append(candidates, candidate{h, "whatsapp"})
	}
	if len(candidates) == 0 {
		return "", "", false
	}
	best := candidates[0]
	bestAt, _ := a.store.LastActivity(best.handle)
	for _, c := range candidates[1:] {
		if at, ok := a.store.LastActivity(c.handle); ok && at.After(bestAt) {
			best, bestAt = c, at
		}
	}
	return best.handle, best.channel, true
}

func (a *app) handleMobileAuthStart(w http.ResponseWriter, r *http.Request) {
	lang := a.mobileLang(r)
	var in struct {
		Handle string `json:"handle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Handle) == "" {
		writeMobileError(w, http.StatusBadRequest, `нужен {"handle"}`)
		return
	}
	if ok, err := a.mobile.auth.Allow("ip:" + clientIP(r)); err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error"))
		return
	} else if !ok {
		writeMobileError(w, http.StatusTooManyRequests, i18n.T(lang, "mobile.too_many_device_requests"))
		return
	}
	handle, channel, found := a.resolveMobileHandle(r.Context(), in.Handle)
	if found {
		lang = a.userLang(handle)
	}
	rateKey := "h:" + strings.ToLower(strings.TrimSpace(in.Handle))
	if ok, err := a.mobile.auth.Allow(rateKey); err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error"))
		return
	} else if !ok {
		writeMobileError(w, http.StatusTooManyRequests, i18n.T(lang, "mobile.too_many_code_requests"))
		return
	}
	if !found {
		a.log.Info("mobile: auth/start", "result", "not found")
		writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": ""})
		return
	}
	code, err := a.mobile.auth.IssueCode(handle)
	if err != nil {
		a.log.Info("mobile: auth/start", "result", "send failed: "+err.Error())
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.code_send_failed"))
		return
	}
	// mobileCodeText goes to the person's chat channel (Telegram/WhatsApp/
	// iMessage), not the mobile app itself — translated with the same lang
	// (the two converge on the same handle/store.User.Lang).
	if err := a.mobile.router.Send(r.Context(), handle, i18n.T(lang, "mobile.code_text", code)); err != nil {
		a.log.Info("mobile: auth/start", "result", "send failed: "+err.Error())
		writeMobileError(w, http.StatusBadGateway, i18n.T(lang, "mobile.code_send_failed"))
		return
	}
	a.log.Info("mobile: auth/start", "result", channel)
	writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": channel})
}

// mobileAuthErrorText maps one of auth.go's sentinel VerifyCode errors to a
// translated message — not err.Error(), which is only an internal English/
// Russian identity string now (see internal/mobileapi/auth.go).
func mobileAuthErrorText(err error, lang string) string {
	switch {
	case errors.Is(err, mobileapi.ErrCodeExpired):
		return i18n.T(lang, "mobile.code_expired")
	case errors.Is(err, mobileapi.ErrCodeBlocked):
		return i18n.T(lang, "mobile.code_blocked")
	case errors.Is(err, mobileapi.ErrNoPendingCode), errors.Is(err, mobileapi.ErrCodeWrong):
		return i18n.T(lang, "mobile.code_wrong")
	default:
		return i18n.T(lang, "mobile.code_wrong")
	}
}

func (a *app) handleMobileAuthVerify(w http.ResponseWriter, r *http.Request) {
	lang := a.mobileLang(r)
	var in struct{ Handle, Code string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Handle == "" || in.Code == "" {
		writeMobileError(w, http.StatusBadRequest, `нужен {"handle","code"}`)
		return
	}
	handle, _, found := a.resolveMobileHandle(r.Context(), in.Handle)
	if !found {
		writeMobileError(w, http.StatusUnauthorized, i18n.T(lang, "mobile.code_wrong"))
		return
	}
	lang = a.userLang(handle)
	err := a.mobile.auth.VerifyCode(handle, strings.TrimSpace(in.Code))
	switch {
	case err == nil:
	case errors.Is(err, mobileapi.ErrCodeBlocked):
		writeMobileError(w, http.StatusTooManyRequests, mobileAuthErrorText(err, lang))
		return
	default:
		writeMobileError(w, http.StatusUnauthorized, mobileAuthErrorText(err, lang))
		return
	}
	token, err := a.mobile.auth.IssueToken(handle)
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error_retry"))
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]string{"token": token, "name": mobileDisplayName(handle)})
}

func (a *app) handleMobileAuthLogout(w http.ResponseWriter, r *http.Request) {
	if token, ok := bearerToken(r); ok {
		_, _ = a.mobile.auth.Revoke(token)
	}
	w.WriteHeader(http.StatusNoContent)
}

// mobileDisplayName is deliberately plain: Ziz keeps no profile name, only a
// first name for the waitlist (never stored long-term) — see onboarding.User.
func mobileDisplayName(handle string) string {
	switch channelForHandle(handle) {
	case "telegram":
		return "Telegram"
	case "whatsapp":
		return "WhatsApp"
	default:
		return "iMessage"
	}
}
