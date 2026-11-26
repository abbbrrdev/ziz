// Package i18n translates the handful of fixed strings the server sends a
// person directly, bypassing the model (login codes, errors, button
// captions, proactive notifications). Everything the model itself writes
// already follows the person's language on its own (see
// internal/agent/agent_handle.go's langReminder) — this package is only for
// the rest: text hardcoded in Go that the model never gets a chance to
// translate.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
)

//go:embed locales/*.json
var localesFS embed.FS

// Langs are the three locales with a full catalog. Any other language code
// a person may be recorded under (see store.User.Lang) renders using the en
// catalog — see Render.
var Langs = []string{"ru", "kk", "en"}

type entry struct {
	simple string
	plural map[string]string // category ("one"/"few"/"many"/"other") -> template
}

var catalog map[string]map[string]entry

func init() {
	catalog = map[string]map[string]entry{}
	for _, lang := range Langs {
		data, err := localesFS.ReadFile("locales/" + lang + ".json")
		if err != nil {
			panic("i18n: missing locale file " + lang + ": " + err.Error())
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			panic("i18n: invalid locale json " + lang + ": " + err.Error())
		}
		m := make(map[string]entry, len(raw))
		for key, v := range raw {
			var s string
			if err := json.Unmarshal(v, &s); err == nil {
				m[key] = entry{simple: s}
				continue
			}
			var forms map[string]string
			if err := json.Unmarshal(v, &forms); err == nil {
				m[key] = entry{plural: forms}
				continue
			}
			panic(fmt.Sprintf("i18n: key %q in %s.json is neither a string nor a {category: string} object", key, lang))
		}
		catalog[lang] = m
	}
}

// Render maps any language code to one of Langs — the three it actually has
// a catalog for. "ru"/"kk"/"en" pass through; empty (store.User.Lang not
// classified yet) means "ru" — the server's behavior before this package
// existed, so nothing changes for a person until they're classified.
// Anything else (a person's explicitly-requested language we don't have
// strings for, e.g. "tr", "zh") falls back to "en", per the task: we keep
// the real code on the person's record, but system strings render in
// English for it.
func Render(lang string) string {
	switch lang {
	case "ru", "kk", "en":
		return lang
	case "":
		return "ru"
	default:
		return "en"
	}
}

func lookup(lang, key string) (entry, bool) {
	m, ok := catalog[lang]
	if !ok {
		return entry{}, false
	}
	e, ok := m[key]
	return e, ok
}

// resolve finds key's entry, trying lang, then en, then ru — the same order
// described in docs/tasks/52-i18n.md: a key missing in one locale (a
// translation not filled in yet) shouldn't surface as a blank or a crash.
func resolve(lang, key string) (entry, bool) {
	lang = Render(lang)
	if e, ok := lookup(lang, key); ok {
		return e, true
	}
	if lang != "en" {
		if e, ok := lookup("en", key); ok {
			return e, true
		}
	}
	if e, ok := lookup("ru", key); ok {
		return e, true
	}
	return entry{}, false
}

// T looks up key in lang's catalog (falling back to en, then ru, then the
// bracketed key itself if truly missing) and, if args are given, formats it
// with fmt.Sprintf. key must resolve to a plain string, not a pluralized
// one — use TN for those.
func T(lang, key string, args ...any) string {
	e, ok := resolve(lang, key)
	if !ok {
		slog.Error("i18n: missing key", "key", key, "lang", lang)
		return "[" + key + "]"
	}
	if e.plural != nil {
		slog.Error("i18n: key is pluralized, call TN instead of T", "key", key, "lang", lang)
		return "[" + key + "]"
	}
	if len(args) == 0 {
		return e.simple
	}
	return fmt.Sprintf(e.simple, args...)
}

// TN selects key's plural form for n (by lang's grammar — see pluralForm)
// and, if args are given, formats it with fmt.Sprintf. n itself is NOT
// implicitly added to args: a template with "%d напоминание" needs the
// caller to pass n again (TN(lang, key, n, n)); a bare word like "день"
// ("5 ..." rendered by the caller as two separate fields) needs no args at
// all (TN(lang, key, n)). This keeps the formatting explicit instead of
// guessing where n belongs in the template.
func TN(lang, key string, n int, args ...any) string {
	e, ok := resolve(lang, key)
	if !ok {
		slog.Error("i18n: missing key", "key", key, "lang", lang)
		return "[" + key + "]"
	}
	tmpl := e.simple
	if e.plural != nil {
		cat := pluralForm(Render(lang), n)
		tmpl = e.plural[cat]
		if tmpl == "" {
			tmpl = e.plural["other"]
		}
		if tmpl == "" {
			for _, v := range e.plural {
				tmpl = v
				break
			}
		}
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

// pluralForm reports which plural category (CLDR-ish: "one"/"few"/"many"/
// "other") a count n takes in lang's grammar.
func pluralForm(lang string, n int) string {
	switch lang {
	case "ru":
		return ruPluralForm(n)
	case "kk":
		// Kazakh nouns don't inflect for count ("3 ескерту", not "ескертулер")
		// — one form covers every n.
		return "other"
	default:
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

func ruPluralForm(n int) string {
	if n < 0 {
		n = -n
	}
	mod10, mod100 := n%10, n%100
	switch {
	case mod10 == 1 && mod100 != 11:
		return "one"
	case mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14):
		return "few"
	default:
		return "many"
	}
}

// DetectLang guesses which of ru/kk/en a person's own message is written
// in — Kazakh-specific letters mean kk, any other Cyrillic means ru,
// anything else means en. It only ever returns one of these three: rarer
// languages are recognized by the model itself, from an explicit request
// (see internal/agent's set_language tool), not by this heuristic.
func DetectLang(text string) string {
	if strings.ContainsAny(text, "әғқңөұүһ") {
		return "kk"
	}
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			return "ru"
		}
	}
	return "en"
}

// FromAcceptLanguage picks ru/kk/en from an HTTP Accept-Language header
// (e.g. "en-US,en;q=0.9,ru;q=0.8") for anonymous public pages that have no
// signed-in owner to read a stored Lang from (/privacy, a mini-site's or
// helper's "page not found"). Defaults to "ru" — same as an empty
// store.User.Lang — when the header is empty or names none of the three.
func FromAcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		if i := strings.IndexByte(tag, ';'); i >= 0 {
			tag = tag[:i]
		}
		if i := strings.IndexAny(tag, "-_"); i >= 0 {
			tag = tag[:i]
		}
		switch strings.ToLower(strings.TrimSpace(tag)) {
		case "ru":
			return "ru"
		case "kk":
			return "kk"
		case "en":
			return "en"
		}
	}
	return "ru"
}

// HasLetters reports whether text contains at least one letter — used to
// skip language detection on messages that are only emoji/digits/
// punctuation, which would otherwise look like "en" (DetectLang's default)
// and wrongly start a streak away from the person's actual language.
func HasLetters(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
