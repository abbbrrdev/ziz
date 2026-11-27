package agent

import "time"

// mailDraftPreview is everything email_send_draft's confirmation card needs
// to show (docs/security-audit-2026-11.md #9) — Gmail's own CreateDraft
// response is just an opaque id, so email_draft_reply remembers the
// recipient/subject/body it just composed here, keyed by that id.
type mailDraftPreview struct {
	To, Subject, Body string
	at                time.Time
}

// mailDraftTTL bounds how long a draft preview stays in memory — generous
// for a person to see the card and answer it, small enough that an
// never-sent draft doesn't linger in this process forever.
const mailDraftTTL = 24 * time.Hour

func (a *Agent) rememberMailDraft(id string, p mailDraftPreview) {
	a.mailDraftMu.Lock()
	defer a.mailDraftMu.Unlock()
	if a.mailDraftPreviews == nil {
		a.mailDraftPreviews = map[string]mailDraftPreview{}
	}
	p.at = a.now()
	a.mailDraftPreviews[id] = p
	for existingID, existing := range a.mailDraftPreviews {
		if a.now().Sub(existing.at) > mailDraftTTL {
			delete(a.mailDraftPreviews, existingID)
		}
	}
}

func (a *Agent) mailDraftPreview(id string) (mailDraftPreview, bool) {
	a.mailDraftMu.Lock()
	defer a.mailDraftMu.Unlock()
	p, ok := a.mailDraftPreviews[id]
	if !ok || a.now().Sub(p.at) > mailDraftTTL {
		return mailDraftPreview{}, false
	}
	return p, true
}
