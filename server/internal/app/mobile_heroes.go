package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/telegram"
)

type heroView struct {
	heroes.Hero
	Mine    bool   `json:"mine"`
	Popular bool   `json:"popular"`
	Status  string `json:"status"`
	Online  bool   `json:"online"`
}

func (a *app) heroView(h heroes.Hero, viewer string) heroView {
	return heroView{Hero: h, Mine: h.Owner == viewer, Popular: a.mobile.heroes.Popularity(h.ID) > 0, Status: "ИИ", Online: false}
}
func (a *app) heroChat(h heroes.Hero, viewer string) mobileapi.Chat {
	chat := mobileapi.Chat{ID: "hero-" + h.ID, Kind: "hero", Title: h.Name, Avatar: mobileapi.Avatar{Kind: "hero", Color: h.Color, Icon: h.Icon}, IsAI: true, HeroID: h.ID, UpdatedAt: iso(h.CreatedAt)}
	if messages, err := a.mobile.heroes.History(viewer, h.ID); err == nil && len(messages) > 0 {
		last := messages[len(messages)-1]
		chat.LastMessage = last.Text
		chat.UpdatedAt = iso(last.CreatedAt)
	}
	return chat
}
func (a *app) heroesEnabled(w http.ResponseWriter, owner string) bool {
	if a.mobile == nil || a.mobile.heroes == nil {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(owner), "heroes.disabled"))
		return false
	}
	return true
}
func (a *app) handleMobileHeroesList(w http.ResponseWriter, r *http.Request, owner string) {
	if !a.heroesEnabled(w, owner) {
		return
	}
	list := a.mobile.heroes.List(owner)
	out := make([]heroView, 0, len(list))
	for _, h := range list {
		out = append(out, a.heroView(h, owner))
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"heroes": out})
}
func (a *app) checkHero(w http.ResponseWriter, r *http.Request, owner string, h heroes.Hero) bool {
	if h.Visibility == "friends" {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.friends_unavailable"))
		return false
	}
	if h.Visibility != "me" && len(moderationText(h)) > 3500 {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.public_too_long"))
		return false
	}
	ok, err := heroes.NewEngine(a.mobile.heroes, a.mobile.heroesLLM).CheckPublication(r.Context(), h)
	if err != nil {
		writeMobileError(w, http.StatusBadGateway, i18n.T(a.userLang(owner), "heroes.check_unavailable"))
		return false
	}
	if !ok {
		writeMobileError(w, http.StatusUnprocessableEntity, i18n.T(a.userLang(owner), "heroes.rejected"))
		return false
	}
	return true
}
func moderationText(h heroes.Hero) string {
	return fmt.Sprintf("ИИ-герой на модерации\n%s\n%s\nЧерты: %s", h.Name, h.Bio, strings.Join(h.Traits, ", "))
}
func (a *app) handleMobileHeroesCreate(w http.ResponseWriter, r *http.Request, owner string) {
	if !a.heroesEnabled(w, owner) {
		return
	}
	var input heroes.Hero
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.read_failed"))
		return
	}
	if !a.checkHero(w, r, owner, input) {
		return
	}
	h, err := a.mobile.heroes.Create(owner, input)
	if err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.invalid"))
		return
	}
	if h.Visibility != "me" {
		a.queueHeroModeration(r.Context(), h)
	}
	writeMobileJSON(w, http.StatusCreated, map[string]any{"hero": a.heroView(h, owner), "chat": a.heroChat(h, owner)})
}
func (a *app) handleMobileHeroesUpdate(w http.ResponseWriter, r *http.Request, owner string) {
	if !a.heroesEnabled(w, owner) {
		return
	}
	id := r.PathValue("id")
	current, ok := a.mobile.heroes.Get(owner, id)
	if !ok || current.Owner != owner {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(owner), "heroes.not_found"))
		return
	}
	var h heroes.Hero
	if json.NewDecoder(r.Body).Decode(&h) != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.read_failed"))
		return
	}
	if !a.checkHero(w, r, owner, h) {
		return
	}
	h, err := a.mobile.heroes.Update(owner, id, h)
	if err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(owner), "heroes.update_failed"))
		return
	}
	if h.Visibility != "me" {
		a.queueHeroModeration(r.Context(), h)
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"hero": a.heroView(h, owner), "chat": a.heroChat(h, owner)})
}
func (a *app) handleMobileHeroesDelete(w http.ResponseWriter, r *http.Request, owner string) {
	if !a.heroesEnabled(w, owner) {
		return
	}
	ok, err := a.mobile.heroes.Delete(owner, r.PathValue("id"))
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(a.userLang(owner), "heroes.delete_failed"))
		return
	}
	if !ok {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(owner), "heroes.not_found"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *app) handleMobileHeroOpenChat(w http.ResponseWriter, r *http.Request, viewer string) {
	if !a.heroesEnabled(w, viewer) {
		return
	}
	h, ok := a.mobile.heroes.Get(viewer, r.PathValue("id"))
	if !ok {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(viewer), "heroes.not_found"))
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"chat": a.heroChat(h, viewer)})
}
func (a *app) queueHeroModeration(ctx context.Context, h heroes.Hero) {
	r := a.mobile.router
	if r.tg == nil || a.cfg.OperatorChat == "" || len(a.cfg.Operators) == 0 {
		return
	}
	chat, ok := strings.CutPrefix(a.cfg.OperatorChat, "tg:")
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chat, 10, 64)
	if err != nil {
		return
	}
	data := h.ID + ":" + strconv.FormatUint(h.Revision, 10)
	text := moderationText(h)
	if err := r.tg.SendCard(ctx, id, text, [][]telegram.InlineButton{{{Text: i18n.T(a.userLang(a.cfg.OperatorChat), "heroes.approve"), Data: "hero_yes:" + data}, {Text: i18n.T(a.userLang(a.cfg.OperatorChat), "heroes.reject"), Data: "hero_no:" + data}}}); err != nil {
		a.log.Warn("heroes moderation: notification failed")
	}
}
func (a *app) handleHeroModeration(ctx context.Context, r router, operator, callback, data string) {
	if _, ok := a.cfg.Operators[operator]; !ok || a.mobile == nil || a.mobile.heroes == nil {
		if r.tg != nil {
			_ = r.tg.AnswerCallbackAlert(ctx, callback, i18n.T(a.userLang(operator), "heroes.no_access"))
		}
		return
	}
	approved := strings.HasPrefix(data, "hero_yes:")
	prefix := "hero_no:"
	if approved {
		prefix = "hero_yes:"
	}
	raw, ok := strings.CutPrefix(data, prefix)
	if !ok {
		return
	}
	id, revision, ok := strings.Cut(raw, ":")
	if !ok {
		return
	}
	rev, err := strconv.ParseUint(revision, 10, 64)
	if err != nil {
		return
	}
	h, ok := a.mobile.heroes.Pending(id)
	if !ok {
		return
	}
	status := "rejected"
	if approved {
		status = "approved"
	}
	if err = a.mobile.heroes.SetPublication(h.Owner, id, status, rev); err != nil {
		if r.tg != nil {
			_ = r.tg.AnswerCallbackAlert(ctx, callback, i18n.T(a.userLang(operator), "heroes.stale"))
		}
		return
	}
	if r.tg != nil {
		_ = r.tg.AnswerCallback(ctx, callback, i18n.T(a.userLang(operator), "heroes.decision_saved"))
	}
}
