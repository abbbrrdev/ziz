package store

import (
	"fmt"
	"strings"
)

// SetPhone saves handle's own phone number (set_my_phone), normalized to
// "+7…". Rejects anything that doesn't look like a Kazakh/Russian number.
func (st *Store) SetPhone(handle, phone string) (string, error) {
	norm := normalizePhone(phone)
	if norm == "" {
		return "", fmt.Errorf("не похоже на номер телефона: %q", phone)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).Phone = norm
	return norm, st.saveLocked()
}

// FindByPhone looks up which person a phone number belongs to (an incoming
// call's caller ID) — the reverse of SetPhone. false means nobody has
// registered that number.
func (st *Store) FindByPhone(phone string) (handle string, ok bool) {
	norm := normalizePhone(phone)
	if norm == "" {
		return "", false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for h, u := range st.s.Users {
		if u.Phone == norm {
			return h, true
		}
	}
	return "", false
}

// normalizePhone keeps just the digits and renders a Kazakh/Russian number
// as "+7…"; anything else (wrong length, no digits at all) is rejected.
func normalizePhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	if len(d) != 11 || d[0] != '7' {
		return ""
	}
	return "+" + d
}

// AllowCallToday reports whether one more phone call may be placed for
// handle today (ZIZ_CALLS_USER_MAX_DAY), without counting it yet — call
// MarkCallSent once the call actually starts. Mirrors AllowProactive/
// MarkProactiveSent.
func (st *Store) AllowCallToday(handle, today string, limit int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.CallsDate != today {
		return true
	}
	return u.CallsCount < limit
}

// MarkCallSent records that a phone call was placed for handle today.
func (st *Store) MarkCallSent(handle, today string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.CallsDate != today {
		u.CallsDate, u.CallsCount = today, 0
	}
	u.CallsCount++
	return st.saveLocked()
}
