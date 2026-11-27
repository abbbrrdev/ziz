package templates

import "github.com/rauan/ziz/internal/i18n"

// UI holds the static page chrome (section headers, RSVP button text, …)
// in whatever language(s) SiteContent.Lang asks for. Free text the person
// dictated (title, story, program items, …) is never translated here.
type UI struct {
	When        string
	Venue       string
	Address     string
	DressCode   string
	MapLink     string
	Program     string
	Gallery     string
	Contact     string
	RSVPHeader  string
	RSVPYes     string
	RSVPMaybe   string
	RSVPNo      string
	RSVPName    string
	RSVPGuests  string
	RSVPWish    string
	RSVPSubmit  string
	RSVPAnother string
	Where       string
	GoogleMaps  string
	TwoGIS      string
	MadeWith    string
	Call        string
	RSVPNote    string
	Countdown   string
	Days        string
	Hours       string
	Minutes     string
	Seconds     string
	Colors      string
	Open        string
	Waiting     string
	DearGuests  string
	WithLove    string

	// Meetup only (задача 50).
	MeetupOptionsLabel  string
	MeetupHostLabel     string
	MeetupHostNoteLabel string
}

// pick resolves one label for lang from internal/i18n's shared catalog (key
// under "sites.ui.*", ru and kk only — there's no English mode here: a
// mini-site's language is the host's own choice, not detected per guest,
// see docs/tasks/52-i18n.md §1.8): kk alone for LangKK, "ru / kk" for
// LangBoth, ru for everything else (including the empty default).
func pick(key string, lang Lang) string {
	switch lang {
	case LangKK:
		return i18n.T("kk", key)
	case LangBoth:
		return i18n.T("ru", key) + " / " + i18n.T("kk", key)
	default:
		return i18n.T("ru", key)
	}
}

func newUI(lang Lang) UI {
	return UI{
		When:        pick("sites.ui.when", lang),
		Venue:       pick("sites.ui.venue", lang),
		Address:     pick("sites.ui.address", lang),
		DressCode:   pick("sites.ui.dress_code", lang),
		MapLink:     pick("sites.ui.map_link", lang),
		Program:     pick("sites.ui.program", lang),
		Gallery:     pick("sites.ui.gallery", lang),
		Contact:     pick("sites.ui.contact", lang),
		RSVPHeader:  pick("sites.ui.rsvp_header", lang),
		RSVPYes:     pick("sites.ui.rsvp_yes", lang),
		RSVPMaybe:   pick("sites.ui.rsvp_maybe", lang),
		RSVPNo:      pick("sites.ui.rsvp_no", lang),
		RSVPName:    pick("sites.ui.rsvp_name", lang),
		RSVPGuests:  pick("sites.ui.rsvp_guests", lang),
		RSVPWish:    pick("sites.ui.rsvp_wish", lang),
		RSVPSubmit:  pick("sites.ui.rsvp_submit", lang),
		RSVPAnother: pick("sites.ui.rsvp_another", lang),
		Where:       pick("sites.ui.where", lang),
		GoogleMaps:  "Google Maps",
		TwoGIS:      pick("sites.ui.twogis", lang),
		MadeWith:    pick("sites.ui.made_with", lang),
		Call:        pick("sites.ui.call", lang),
		Countdown:   pick("sites.ui.countdown", lang),
		Days:        pick("sites.ui.days", lang),
		Hours:       pick("sites.ui.hours", lang),
		Minutes:     pick("sites.ui.minutes", lang),
		Seconds:     pick("sites.ui.seconds", lang),
		Colors:      pick("sites.ui.colors", lang),
		Open:        pick("sites.ui.open", lang),
		Waiting:     pick("sites.ui.waiting", lang),
		DearGuests:  pick("sites.ui.dear_guests", lang),
		WithLove:    pick("sites.ui.with_love", lang),
		RSVPNote:    pick("sites.ui.rsvp_note", lang),

		MeetupOptionsLabel:  pick("sites.ui.meetup_options", lang),
		MeetupHostLabel:     pick("sites.ui.meetup_host", lang),
		MeetupHostNoteLabel: pick("sites.ui.meetup_host_note", lang),
	}
}
