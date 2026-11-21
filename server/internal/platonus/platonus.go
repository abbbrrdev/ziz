// Package platonus connects to a person's Platonus account — the ASP.NET
// student portal most Kazakh universities use for grades, schedule and
// attendance. Platonus has no public API and no OAuth, only an email+password
// web form, so Ziz holds the password encrypted at rest (internal/crypt,
// AES-256-GCM under ZIZ_SECRET_KEY) and logs in itself through a headless
// browser (internal/browser) when it needs a fresh look at the account.
//
// This is a deliberate exception to the no-stored-password convention used
// for eGov/banking (see internal/agent/gov.go): Platonus only ever shows
// grades/schedule, never money or a legal signature, so the risk is lower —
// but the password is still real, so treat Store as sensitive data exactly
// like internal/connector's tokens.
package platonus

import "time"

// Credential is one person's saved Platonus login. Password is encrypted at
// rest the same way internal/connector encrypts OAuth tokens — plaintext only
// while held in memory for an actual login attempt.
type Credential struct {
	Owner    string `json:"owner"`
	URL      string `json:"url"`
	Email    string `json:"email"`
	Password string `json:"password"`

	Added       time.Time `json:"added"`
	LastChecked time.Time `json:"last_checked,omitempty"`
	// LastSnapshot is a hash of the last scraped dashboard text, used to
	// notice "something changed" without storing grades/schedule content
	// itself (see docs/architecture/platonus.md on why parsing specific
	// tables is deferred until a real page sample is available).
	LastSnapshot string `json:"last_snapshot,omitempty"`
	// LastSummary is the short human-readable line shown after the last
	// successful check — what platonus_status replays without logging in
	// again.
	LastSummary string `json:"last_summary,omitempty"`
}
