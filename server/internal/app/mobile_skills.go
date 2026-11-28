package app

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
)

// mobileSkillDefs lists Ziz's real capabilities for handle, each tied to its
// ZIZ_* feature flag — docs/tasks/48-mobile-api.md point 5. Icons come from
// mobile's SkillIcon union (phone|mail|calendar|food|search|gov|doc|grid);
// 'grid' stands in wherever nothing closer fits.
func (a *app) mobileSkillDefs(handle string) []mobileapi.SkillDef {
	lang := a.userLang(handle)
	outreachOn := a.cfg.Has(config.ChannelWhatsApp) && a.outreach != nil
	google := i18n.T(lang, "mobile.skill_google_subtitle")
	if a.google != nil && a.google.Connected(handle) {
		if email := a.google.Email(handle); email != "" {
			google = i18n.T(lang, "mobile.skill_google_connected_as", email)
		} else {
			google = i18n.T(lang, "mobile.skill_google_connected")
		}
	}
	return []mobileapi.SkillDef{
		{ID: "calls", Title: i18n.T(lang, "mobile.skill_calls_title"), Subtitle: i18n.T(lang, "mobile.skill_calls_subtitle"), Icon: "phone", Color: "#2FA35A", Section: "catalog", GloballyEnabled: outreachOn},
		{ID: "meetup", Title: i18n.T(lang, "mobile.skill_meetup_title"), Subtitle: i18n.T(lang, "mobile.skill_meetup_subtitle"), Icon: "calendar", Color: "#2FA35A", Section: "catalog", GloballyEnabled: a.cfg.Meetup},
		{ID: "live-calls", Title: i18n.T(lang, "mobile.skill_live_calls_title"), Subtitle: i18n.T(lang, "mobile.skill_live_calls_subtitle"), Icon: "phone", Color: "#2FA35A", Section: "catalog", GloballyEnabled: a.cfg.LiveCalls},
		{ID: "invites", Title: i18n.T(lang, "mobile.skill_invites_title"), Subtitle: i18n.T(lang, "mobile.skill_invites_subtitle"), Icon: "mail", Color: "#7A1424", Section: "catalog", GloballyEnabled: a.cfg.Sites},
		{ID: "google", Title: i18n.T(lang, "mobile.skill_google_title"), Subtitle: google, Icon: "calendar", Color: "#E5484D", Section: "catalog", GloballyEnabled: a.google != nil},
		{ID: "food", Title: i18n.T(lang, "mobile.skill_food_title"), Subtitle: i18n.T(lang, "mobile.skill_food_subtitle"), Icon: "food", Color: "#FF8A3D", Section: "catalog", GloballyEnabled: a.cfg.Helpers},
		{ID: "photo-actions", Title: i18n.T(lang, "mobile.skill_photo_actions_title"), Subtitle: i18n.T(lang, "mobile.skill_photo_actions_subtitle"), Icon: "grid", Color: "#8B5CF6", Section: "catalog", GloballyEnabled: a.cfg.PhotoActions},
		{ID: "photo-search", Title: i18n.T(lang, "mobile.skill_photo_search_title"), Subtitle: i18n.T(lang, "mobile.skill_photo_search_subtitle"), Icon: "search", Color: "#3B82F6", Section: "catalog", GloballyEnabled: a.cfg.PhotoShop},
		{ID: "egov", Title: i18n.T(lang, "mobile.skill_egov_title"), Subtitle: i18n.T(lang, "mobile.skill_egov_subtitle"), Icon: "gov", Color: "#11606A", Section: "catalog", GloballyEnabled: a.cfg.Gov},
		{ID: "statements", Title: i18n.T(lang, "mobile.skill_statements_title"), Subtitle: i18n.T(lang, "mobile.skill_statements_subtitle"), Icon: "doc", Color: "#45454C", Section: "catalog", GloballyEnabled: a.cfg.Statements},
		{ID: "flights", Title: i18n.T(lang, "mobile.skill_flights_title"), Subtitle: i18n.T(lang, "mobile.skill_flights_subtitle"), Icon: "grid", Color: "#1F5BFF", Section: "catalog", GloballyEnabled: a.cfg.Flights},
		{ID: "rates", Title: i18n.T(lang, "mobile.skill_rates_title"), Subtitle: i18n.T(lang, "mobile.skill_rates_subtitle"), Icon: "grid", Color: "#2FA35A", Section: "catalog", GloballyEnabled: true},
		{ID: "photo-edit", Title: i18n.T(lang, "mobile.skill_photo_edit_title"), Subtitle: i18n.T(lang, "mobile.skill_photo_edit_subtitle"), Icon: "grid", Color: "#8B5CF6", Section: "catalog", GloballyEnabled: a.cfg.PhotoEdit},
		{ID: "stickers", Title: i18n.T(lang, "mobile.skill_stickers_title"), Subtitle: i18n.T(lang, "mobile.skill_stickers_subtitle"), Icon: "grid", Color: "#FFB020", Section: "catalog", GloballyEnabled: a.cfg.Stickers},
		{ID: "doc-templates", Title: i18n.T(lang, "mobile.skill_doc_templates_title"), Subtitle: i18n.T(lang, "mobile.skill_doc_templates_subtitle"), Icon: "doc", Color: "#111114", Section: "catalog", GloballyEnabled: a.cfg.DocTemplates},
		{ID: "platonus", Title: "Platonus", Subtitle: i18n.T(lang, "mobile.skill_platonus_subtitle"), Icon: "grid", Color: "#0E7490", Section: "catalog", GloballyEnabled: a.cfg.Platonus},
	}
}

// agentModuleSkillID maps internal/agent's static-prompt module ids
// (persona.go's promptModules) to the mobile app's personal skill-toggle
// id, for the modules that actually have one. Most modules (kino, memory,
// reminders, …) have no mobile toggle at all — skillGate below leaves
// those vacuously enabled, gated only by their own ZIZ_* flag.
var agentModuleSkillID = map[string]string{
	"photo_actions":     "photo-actions",
	"google":            "google",
	"flights":           "flights",
	"platonus":          "platonus",
	"bookings_outreach": "calls",
	"calls":             "calls",
	"live_calls":        "live-calls",
	"meetup":            "meetup",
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
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(handle), "mobile.skill_enabled_required"))
		return
	}
	lang := a.userLang(handle)
	skill, err := a.mobile.skills.SetEnabled(handle, id, in.Enabled, a.mobileSkillDefs(handle))
	switch {
	case errors.Is(err, mobileapi.ErrSkillUnavailable):
		writeMobileError(w, http.StatusConflict, i18n.T(lang, "mobile.skill_unavailable"))
		return
	case err != nil:
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.skill_not_found"))
		return
	}
	writeMobileJSON(w, http.StatusOK, skill)
}
