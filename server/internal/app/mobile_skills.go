package app

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/mobileapi"
)

// mobileSkillDefs lists Ziz's real capabilities for handle, each tied to its
// ZIZ_* feature flag — docs/tasks/48-mobile-api.md point 5. Icons come from
// mobile's SkillIcon union (phone|mail|calendar|food|search|gov|doc|grid);
// 'grid' stands in wherever nothing closer fits.
func (a *app) mobileSkillDefs(handle string) []mobileapi.SkillDef {
	outreachOn := a.cfg.Has(config.ChannelWhatsApp) && a.outreach != nil
	google := "Почта и встречи"
	if a.google != nil && a.google.Connected(handle) {
		if email := a.google.Email(handle); email != "" {
			google = "Подключено: " + email
		} else {
			google = "Подключено"
		}
	}
	return []mobileapi.SkillDef{
		{ID: "calls", Title: "Брони и звонки", Subtitle: "Звонит в рестораны, салоны, кино", Icon: "phone", Color: "#2FA35A", Section: "catalog", GloballyEnabled: outreachOn},
		{ID: "invites", Title: "Приглашения", Subtitle: "Сайты на свадьбу, той, день рождения", Icon: "mail", Color: "#7A1424", Section: "catalog", GloballyEnabled: a.cfg.Sites},
		{ID: "google", Title: "Gmail и Календарь", Subtitle: google, Icon: "calendar", Color: "#E5484D", Section: "catalog", GloballyEnabled: a.google != nil},
		{ID: "food", Title: "Трекер питания", Subtitle: "Фото тарелки — и запись готова", Icon: "food", Color: "#FF8A3D", Section: "catalog", GloballyEnabled: a.cfg.Helpers},
		{ID: "photo-search", Title: "Найти по фото", Subtitle: "Где купить вещь в Казахстане", Icon: "search", Color: "#3B82F6", Section: "catalog", GloballyEnabled: a.cfg.PhotoShop},
		{ID: "egov", Title: "Документы и eGov", Subtitle: "Сроки прав, страховки, техосмотра", Icon: "gov", Color: "#11606A", Section: "catalog", GloballyEnabled: a.cfg.Gov},
		{ID: "statements", Title: "Разбор выписки", Subtitle: "Найдёт лишние подписки", Icon: "doc", Color: "#45454C", Section: "catalog", GloballyEnabled: a.cfg.Statements},
		{ID: "flights", Title: "Авиабилеты", Subtitle: "Поиск цен и слежение за ними", Icon: "grid", Color: "#1F5BFF", Section: "catalog", GloballyEnabled: a.cfg.Flights},
		{ID: "rates", Title: "Курс тенге", Subtitle: "Доллар, евро, рубль", Icon: "grid", Color: "#2FA35A", Section: "catalog", GloballyEnabled: true},
		{ID: "photo-edit", Title: "Редактирование фото", Subtitle: "Убрать фон, товар на белом, улучшить", Icon: "grid", Color: "#8B5CF6", Section: "catalog", GloballyEnabled: a.cfg.PhotoEdit},
		{ID: "stickers", Title: "Стикеры", Subtitle: "Набор стикеров по описанию", Icon: "grid", Color: "#FFB020", Section: "catalog", GloballyEnabled: a.cfg.Stickers},
		{ID: "doc-templates", Title: "Документы по образцу", Subtitle: "Счёт, письмо — по вашему шаблону", Icon: "doc", Color: "#111114", Section: "catalog", GloballyEnabled: a.cfg.DocTemplates},
		{ID: "platonus", Title: "Platonus", Subtitle: "Оценки и расписание вуза", Icon: "grid", Color: "#0E7490", Section: "catalog", GloballyEnabled: a.cfg.Platonus},
	}
}

// agentModuleSkillID maps internal/agent's static-prompt module ids
// (persona.go's promptModules) to the mobile app's personal skill-toggle
// id, for the modules that actually have one. Most modules (kino, memory,
// reminders, …) have no mobile toggle at all — skillGate below leaves
// those vacuously enabled, gated only by their own ZIZ_* flag.
var agentModuleSkillID = map[string]string{
	"google":            "google",
	"flights":           "flights",
	"platonus":          "platonus",
	"bookings_outreach": "calls",
	"calls":             "calls",
	"helpers":           "food",
}

// skillGate is agent.SkillGate: whether handle personally enabled
// moduleID, for the subset of modules with a corresponding mobile skill
// (agentModuleSkillID). Wired once at startup (main.go) — a.mobile may
// still be nil then (ZIZ_MOBILE is set up later, in serve.go); that's fine,
// this reads it fresh on every call.
func (a *app) skillGate(handle, moduleID string) bool {
	if a.mobile == nil {
		return true
	}
	skillID, mapped := agentModuleSkillID[moduleID]
	if !mapped {
		return true
	}
	for _, def := range a.mobileSkillDefs(handle) {
		if def.ID == skillID {
			return a.mobile.skills.Enabled(handle, def)
		}
	}
	return true
}

func (a *app) handleMobileSkillsList(w http.ResponseWriter, _ *http.Request, handle string) {
	writeMobileJSON(w, http.StatusOK, map[string]any{"skills": a.mobile.skills.Build(handle, a.mobileSkillDefs(handle))})
}

func (a *app) handleMobileSkillPatch(w http.ResponseWriter, r *http.Request, handle string) {
	id := r.PathValue("id")
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeMobileError(w, http.StatusBadRequest, `нужен {"enabled"}`)
		return
	}
	skill, err := a.mobile.skills.SetEnabled(handle, id, in.Enabled, a.mobileSkillDefs(handle))
	switch {
	case errors.Is(err, mobileapi.ErrSkillUnavailable):
		writeMobileError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeMobileError(w, http.StatusNotFound, "Навык не найден")
		return
	}
	writeMobileJSON(w, http.StatusOK, skill)
}

// Heroes don't exist yet — docs/tasks/48-mobile-api.md point 6.
func (a *app) handleMobileHeroesList(w http.ResponseWriter, _ *http.Request, _ string) {
	writeMobileJSON(w, http.StatusOK, map[string]any{"heroes": []any{}})
}

func (a *app) handleMobileHeroesCreate(w http.ResponseWriter, _ *http.Request, _ string) {
	writeMobileError(w, http.StatusNotImplemented, "Герои скоро появятся")
}
