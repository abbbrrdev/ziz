package store

import "github.com/rauan/ziz/internal/i18n"

// SetLang records an explicit language request ("говори по-казахски",
// "speak English", …) — see internal/agent's set_language tool, its only
// caller. It takes effect immediately and resets the automatic-detection
// streak, unlike DetectAndUpdateLang which needs two messages in a row.
// Unlike that method, it accepts any ISO 639-1 code, not just ru/kk/en —
// internal/i18n.Render falls back to English for system strings in a
// language we have no catalog for, but the real code stays on the record.
func (st *Store) SetLang(handle, lang string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	u.Lang = lang
	u.LangCandidate = ""
	u.LangStreak = 0
	return st.saveLocked()
}

// DetectAndUpdateLang runs internal/i18n.DetectLang on a person's own
// message and, only once the same language shows up two messages in a
// row, commits it as Lang (docs/tasks/52-i18n.md §3) — one stray
// off-language message doesn't flip an otherwise-settled person. A message
// with no letters at all (just emoji/digits/punctuation) is skipped
// entirely: DetectLang would default such text to "en" and wrongly move
// the streak. Returns the resulting Lang (unchanged if this call didn't
// move the streak).
func (st *Store) DetectAndUpdateLang(handle, text string) (string, error) {
	if !i18n.HasLetters(text) {
		return st.User(handle, 0).Lang, nil
	}
	detected := i18n.DetectLang(text)
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if detected == u.LangCandidate {
		u.LangStreak++
	} else {
		u.LangCandidate = detected
		u.LangStreak = 1
	}
	if u.LangStreak >= 2 && u.Lang != detected {
		u.Lang = detected
	}
	return u.Lang, st.saveLocked()
}

// SeedLangFromHint sets Lang only if it's still unclassified — used for
// Telegram's language_code on a brand-new contact's very first update,
// before they've typed anything DetectAndUpdateLang could run on. lang
// must be "ru" or "kk" (the caller maps Telegram's code — see
// internal/app/onboarding.go); anything else (including "en", which is
// also system strings' default fallback) is left for the first real
// message to decide, per docs/tasks/52-i18n.md §3.
func (st *Store) SeedLangFromHint(handle, lang string) error {
	if lang != "ru" && lang != "kk" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.Lang != "" {
		return nil
	}
	u.Lang = lang
	return st.saveLocked()
}
