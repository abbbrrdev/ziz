package store

import (
	"strings"
	"time"
)

// LastActivity returns when handle's most recent history turn happened,
// without creating a record for a handle Ziz has never actually talked to
// (unlike User, which always creates one) — internal/mobileapi uses this to
// recognize someone who got in via ZIZ_OPERATORS/ZIZ_ALLOWED_HANDLES rather
// than onboarding, and to break a tie between two channels for the same
// phone number.
func (st *Store) LastActivity(handle string) (time.Time, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	u, ok := st.s.Users[handle]
	if !ok || len(u.History) == 0 {
		return time.Time{}, false
	}
	return u.History[len(u.History)-1].At, true
}

// HandleByPrefix finds a handle Ziz has conversation history with that
// starts with prefix — e.g. a WhatsApp JID ("wa:7701…@s.whatsapp.net") from
// just its leading digits, which the device suffix can't be reconstructed
// without.
func (st *Store) HandleByPrefix(prefix string) (string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for h, u := range st.s.Users {
		if len(u.History) > 0 && strings.HasPrefix(h, prefix) {
			return h, true
		}
	}
	return "", false
}
