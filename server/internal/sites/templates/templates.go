// Package templates holds the hand-made HTML/CSS pages for Ziz mini-sites
// (задача 23): wedding invitations, toi (қыз ұзату / сүндет той), birthday,
// kids' parties, generic events, a business-card profile and a cafe menu.
// Each Kind ships 2-3 color themes with automatic light/dark variants and
// both ru/kk static labels. The page is built once in Go (html/template,
// context-aware auto-escaping) from a SiteContent value — there is no
// client-side JS and no external font or stylesheet, so the result is a
// single self-contained HTML document.
//
// internal/local (Qwen) fills in SiteContent from the person's answers and
// patches it on edits ("поменяй цвет на бежевый"); internal/sites (storage,
// slugs, RSVP endpoint, photo upload) and the agent tools that drive this
// package are a separate task — this package only turns SiteContent into
// HTML.
package templates

// Kind selects which of the 7 shipped templates to render.
type Kind string

const (
	Wedding      Kind = "wedding"
	Toi          Kind = "toi"
	Birthday     Kind = "birthday"
	Kids         Kind = "kids"
	Event        Kind = "event"
	BusinessCard Kind = "business-card"
	Menu         Kind = "menu"
	// Meetup (задача 50) is a utility page for coordinating one gathering: a
	// guest checks off which of the organizer's evening options work and may
	// offer to host. Unlike the other seven Kinds it is never filled by a
	// model — internal/boardgames builds its SiteContent directly in Go.
	Meetup Kind = "meetup"
)

// Kinds lists every template in a stable order, e.g. for a "какие бывают
// сайты" menu in the agent tool.
var Kinds = []Kind{Wedding, Toi, Birthday, Kids, Event, BusinessCard, Menu, Meetup}

// Valid reports whether k is one of the shipped templates.
func (k Kind) Valid() bool {
	for _, v := range Kinds {
		if v == k {
			return true
		}
	}
	return false
}

// Lang picks the static UI labels (section headers, RSVP button text, …).
// Free text the person dictates (Title, Story, Occasion, …) is used as-is
// regardless of Lang — Qwen already writes it in the requested language(s).
type Lang string

const (
	LangRU   Lang = "ru"
	LangKK   Lang = "kk"
	LangBoth Lang = "both" // both labels shown together, "Дресс-код / Киім үлгісі"
)

// Mode forces a color scheme instead of following the visitor's system
// preference. ModeAuto (the default) follows prefers-color-scheme, which is
// the right choice for almost every site; Mode only exists because an edit
// like "сделай потемнее" needs something to set.
type Mode string

const (
	ModeAuto  Mode = ""
	ModeLight Mode = "light"
	ModeDark  Mode = "dark"
)

// themes lists the palette names each Kind ships, in the order the picker
// (or a bare "поменяй тему") should offer them. The first is the default.
var themes = map[Kind][]string{
	Wedding:      {"ivory", "sage", "navy"},
	Toi:          {"shanyrak", "saiga", "shelk"},
	Birthday:     {"confetti", "pastel", "midnight"},
	Kids:         {"balloon", "jungle", "candy"},
	Event:        {"studio", "neon", "paper"},
	BusinessCard: {"graphite", "cream"},
	Menu:         {"bistro", "chaihana", "mono"},
	Meetup:       {"board"},
}

// Themes returns the palette names of k's classic style.
func Themes(k Kind) []string { return themes[k] }

// StyleClassic is the original layout every Kind has. Other styles are separate designs
// (layout + fonts + ornaments), each with its own palettes.
const StyleClassic = "classic"

// styles lists the extra designs per Kind with their palettes; the first palette is the default.
// Order matters: it is the order a picker offers them.
var styles = map[Kind][]styleDef{
	Wedding: {
		{"bordeaux", []string{"wine", "cocoa"}},
		{"editorial", []string{"rouge", "noir"}},
		{"scrapbook", []string{"sepia", "olive"}},
		{"sketch", []string{"cherry", "ink"}},
		{"noir", []string{"rose", "onyx"}},
		{"harlequin", []string{"scarlet", "cream"}},
		{"powder", []string{"sky", "pearl"}},
		{"olive", []string{"grove", "sage"}},
		{"sweetheart", []string{"red", "blush"}},
		{"film", []string{"mono", "warm"}},
		{"gala", []string{"velvet", "champagne"}},
		{"voyage", []string{"boarding", "sea"}},
	},
}

type styleDef struct {
	Name   string
	Themes []string
}

// Styles returns every design available for k, StyleClassic first.
func Styles(k Kind) []string {
	out := []string{StyleClassic}
	for _, s := range styles[k] {
		out = append(out, s.Name)
	}
	return out
}

// ThemesFor returns the palettes of one style of k (nil for an unknown style).
func ThemesFor(k Kind, style string) []string {
	if style == "" || style == StyleClassic {
		return themes[k]
	}
	for _, s := range styles[k] {
		if s.Name == style {
			return s.Themes
		}
	}
	return nil
}

func validStyle(k Kind, style string) bool { return ThemesFor(k, style) != nil }

// DefaultTheme returns the first (and generally the most neutral) palette
// for k, used when SiteContent.Theme is empty or not one of Themes(k).
func DefaultTheme(k Kind) string {
	t := themes[k]
	if len(t) == 0 {
		return ""
	}
	return t[0]
}

func validTheme(k Kind, style, theme string) bool {
	for _, t := range ThemesFor(k, style) {
		if t == theme {
			return true
		}
	}
	return false
}

// Coordinates is an optional map pin for the venue.
type Coordinates struct {
	Lat float64
	Lon float64
}

// ProgramItem is one line of an event's "программа вечера" — or, for Kind
// Meetup (задача 50), one evening option a guest can check off. ID is only
// used by Meetup, to identify an option across edits independent of its
// position; the other six Kinds leave it empty and never read it.
type ProgramItem struct {
	ID    string
	Time  string
	Title string
}

// Note is a free-form info block: «Подарки», «Пожелания», «Дети», «Трансфер»…
type Note struct {
	Title string
	Text  string
}

// Photo is one already-processed (EXIF stripped, resized, re-encoded by
// internal/sites) image. Templates only ever see the final URL — raw
// uploads never reach this package.
type Photo struct {
	URL string
	Alt string
}

// MenuItem is one line of a cafe/restaurant menu (Kind Menu only).
type MenuItem struct {
	Name  string
	Price string
	Note  string
}

// MenuSection groups MenuItems under a heading ("Напитки", "Горячее", …).
type MenuSection struct {
	Title string
	Items []MenuItem
}

// SiteContent is what Qwen (or the one-shot cloud fallback) produces from
// the person's answers, and what a text edit ("поменяй цвет на бежевый",
// "добавь программу вечера") patches. Render turns it into a full HTML
// page. Fields unused by a given Kind are simply ignored.
type SiteContent struct {
	Kind  Kind
	Style string // one of Styles(Kind); StyleClassic if empty/unknown
	Theme string // one of ThemesFor(Kind, Style); the style's first palette if empty/unknown
	Mode  Mode
	Lang  Lang

	Title    string // headline, e.g. "Айгерим и Арман"
	Occasion string // subtitle under the title: "Қыз ұзату", "Юбилей, 55 лет", "Тұсаукесер"
	Date     string // already formatted for display, e.g. "14 марта 2026"
	DateISO  string // optional "2026-03-14": enables the month calendar and the countdown
	Time     string
	Venue    string
	Address  string
	Map      *Coordinates

	DressCode   string
	DressColors []string // optional palette for guests, "#7B1E2B"; invalid values are dropped
	Story       string   // short free text: how they met, a welcome note, a bio
	Program     []ProgramItem

	Notes []Note // extra blocks: gifts, wishes, kids, transfer…

	RSVP bool // render the RSVP section; the form target is internal/sites's job

	Photos []Photo

	// BusinessCard only.
	Role    string
	Phone   string
	Socials []string

	// Menu only.
	MenuSections []MenuSection
}
