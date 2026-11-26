package app

import "strings"

// userLang reads a person's store.User.Lang (empty — i18n.Render's default
// — if a.store is nil, which only happens in tests that don't wire a real
// store and never cared about translated output). Prefer this over calling
// a.store.User(handle, 0).Lang directly so every one of the many call
// sites touched by docs/tasks/52-i18n.md doesn't need its own nil check.
func (a *app) userLang(handle string) string {
	if a.store == nil {
		return ""
	}
	return a.store.User(handle, 0).Lang
}

// detectLang feeds a person's own raw text to the automatic language
// detector (store.DetectAndUpdateLang, internal/i18n underneath) — called
// at each channel's point of genuine, unmodified human input. Never call
// this with a synthesized system note (e.g. the bracketed "[Я отправил
// голосовое...]" fallbacks in internal/app/telegram.go) or with someone
// else's words relayed through IncomingForwarded — either would log that
// text's language as if the person had written it themselves. See
// docs/tasks/52-i18n.md §3.
func (a *app) detectLang(handle, text string) {
	if a.store == nil || strings.TrimSpace(text) == "" {
		return
	}
	if _, err := a.store.DetectAndUpdateLang(handle, text); err != nil {
		a.log.Warn("lang: detect", "err", err)
	}
}

// telegramLangHint maps Telegram's language_code (e.g. "en", "kk-KZ",
// "ru-RU") to the primary tag store.SeedLangFromHint accepts ("ru"/"kk";
// anything else, including "en", is left for the first real message to
// decide — see docs/tasks/52-i18n.md §3).
func telegramLangHint(code string) string {
	if i := strings.IndexAny(code, "-_"); i >= 0 {
		code = code[:i]
	}
	return strings.ToLower(strings.TrimSpace(code))
}
