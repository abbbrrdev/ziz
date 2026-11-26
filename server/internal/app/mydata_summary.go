package app

import (
	"strings"

	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
)

// directSummary is the "мои данные" fast path's own human-facing message —
// same figures as Summary, but translated via internal/i18n instead of
// tagged "[internal note...]" for the model.
func (m *myDataManager) directSummary(owner, lang string) string {
	user, reminders, known := m.a.store.Personal(owner)
	facts := len(user.Facts)
	if m.a.memory != nil {
		facts += len(m.a.memory.Facts(owner))
	}
	docs, sites := 0, 0
	if m.a.docStore != nil {
		docs = len(m.a.docStore.List(owner))
	}
	if m.a.sites != nil {
		sites = len(m.a.sites.List(owner))
	}
	services := m.connectedServicesLocalized(owner, lang)
	sinceLine := i18n.T(lang, "mydata.since_unknown")
	if known {
		first := user.FirstSeen
		if first.IsZero() && len(user.History) > 0 {
			first = user.History[0].At
		}
		for _, turn := range user.History[1:] {
			if !turn.At.IsZero() && (first.IsZero() || turn.At.Before(first)) {
				first = turn.At
			}
		}
		if !first.IsZero() {
			sinceLine = i18n.T(lang, "mydata.since_known", first.In(m.a.cfg.Location).Format("02.01.2006"))
		}
	}
	return i18n.T(lang, "mydata.summary", facts, docs, sites, len(reminders), strings.Join(services, ", "), sinceLine)
}

// connectedServicesLocalized mirrors connectedServices for direct human-
// facing output — same set of services, translated labels.
func (m *myDataManager) connectedServicesLocalized(owner, lang string) []string {
	services := []string{}
	if m.a.google != nil && m.a.google.Connected(owner) {
		scopes := m.a.google.Scopes(owner)
		labels := []string{}
		if hasGoogleMail(scopes) {
			labels = append(labels, i18n.T(lang, "mydata.service_google_mail"))
		}
		if containsScope(scopes, google.ScopeCalendarEvents) {
			labels = append(labels, i18n.T(lang, "mydata.service_google_calendar"))
		}
		if len(labels) == 0 {
			labels = append(labels, i18n.T(lang, "mydata.service_google_access"))
		}
		services = append(services, i18n.T(lang, "mydata.service_google", strings.Join(labels, ", ")))
	}
	if m.a.connectors != nil && len(m.a.connectors.List(owner)) > 0 {
		services = append(services, i18n.T(lang, "mydata.service_mcp"))
	}
	if m.a.devices != nil && len(m.a.devices.For(owner)) > 0 {
		services = append(services, i18n.T(lang, "mydata.service_desktop"))
	}
	if len(services) == 0 {
		services = []string{i18n.T(lang, "mydata.services_none")}
	}
	return services
}
