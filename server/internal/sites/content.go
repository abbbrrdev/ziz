package sites

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/sites/templates"
)

var (
	hexColor     = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	dateMention  = regexp.MustCompile(`(?i)(\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}\s+(январ|феврал|март|апрел|ма[йя]|июн|июл|август|сентябр|октябр|ноябр|декабр|қаңтар|ақпан|наурыз|сәуір|мамыр|маусым|шілде|тамыз|қыркүйек|қазан|қараша|желтоқсан))`)
	timeMention  = regexp.MustCompile(`\b\d{1,2}:\d{2}\b`)
	phoneMention = regexp.MustCompile(`\d[\d ()-]{6,}\d`)
	addrMention  = regexp.MustCompile(`(?i)(адрес|мекен[ -]?жай|ул\.?|улиц|просп|пр-т|проспект|шоссе|дом\s*\d|\d+\s*,\s*\d+)`)
)

// contentDTO is the strict, lower-case JSON shape used in model tool calls.
// The templates package intentionally stays a rendering-only public API.
type contentDTO struct {
	Kind        string                  `json:"kind"`
	Style       string                  `json:"style"`
	Theme       string                  `json:"theme"`
	Mode        string                  `json:"mode"`
	Lang        string                  `json:"lang"`
	Title       string                  `json:"title"`
	Occasion    string                  `json:"occasion"`
	Date        string                  `json:"date"`
	DateISO     string                  `json:"date_iso"`
	Time        string                  `json:"time"`
	Venue       string                  `json:"venue"`
	Address     string                  `json:"address"`
	Map         *templates.Coordinates  `json:"map"`
	DressCode   string                  `json:"dress_code"`
	DressColors []string                `json:"dress_colors"`
	Story       string                  `json:"story"`
	Program     []templates.ProgramItem `json:"program"`
	Notes       []templates.Note        `json:"notes"`
	RSVP        bool                    `json:"rsvp"`
	Photos      []templates.Photo       `json:"photos"`
	Role        string                  `json:"role"`
	Phone       string                  `json:"phone"`
	Socials     []string                `json:"socials"`
	Menu        []templates.MenuSection `json:"menu_sections"`
}

func contentFromJSON(raw []byte, fallback templates.Kind) (templates.SiteContent, bool) {
	var d contentDTO
	if err := json.Unmarshal(raw, &d); err != nil {
		return defaultContent(fallback), false
	}
	return normalizeContent(templates.SiteContent{
		Kind: templates.Kind(d.Kind), Style: d.Style, Theme: d.Theme, Mode: templates.Mode(d.Mode), Lang: templates.Lang(d.Lang),
		Title: d.Title, Occasion: d.Occasion, Date: d.Date, DateISO: d.DateISO, Time: d.Time, Venue: d.Venue, Address: d.Address,
		Map: d.Map, DressCode: d.DressCode, DressColors: d.DressColors, Story: d.Story, Program: d.Program, Notes: d.Notes,
		RSVP: d.RSVP, Photos: d.Photos, Role: d.Role, Phone: d.Phone, Socials: d.Socials, MenuSections: d.Menu,
	}, fallback), true
}

func defaultContent(kind templates.Kind) templates.SiteContent {
	if !validKind(kind) {
		kind = kindNamed("event")
	}
	return templates.SiteContent{Kind: kind, Style: "classic", Theme: templates.ThemesFor(kind, "classic")[0], Lang: templates.Lang("ru")}
}

// normalizeContent is intentionally forgiving. A bad model field becomes a
// safe default/empty value; creating a site must not fail because Qwen named
// a palette that does not exist.
func normalizeContent(c templates.SiteContent, fallback templates.Kind) templates.SiteContent {
	if !validKind(fallback) {
		fallback = kindNamed("event")
	}
	if !validKind(c.Kind) {
		c.Kind = fallback
	}
	if !contains(templates.Styles(c.Kind), c.Style) {
		c.Style = "classic"
	}
	if !contains(templates.ThemesFor(c.Kind, c.Style), c.Theme) {
		c.Theme = templates.ThemesFor(c.Kind, c.Style)[0]
	}
	if c.Mode != templates.Mode("light") && c.Mode != templates.Mode("dark") {
		c.Mode = templates.Mode("")
	}
	if c.Lang != templates.Lang("ru") && c.Lang != templates.Lang("kk") && c.Lang != templates.Lang("both") {
		c.Lang = templates.Lang("ru")
	}
	c.Title, c.Occasion = clip(c.Title, 160), clip(c.Occasion, 180)
	c.Date, c.Time = clip(c.Date, 80), clip(c.Time, 40)
	c.Venue, c.Address = clip(c.Venue, 160), clip(c.Address, 300)
	c.DressCode, c.Story = clip(c.DressCode, 240), clip(c.Story, 2400)
	c.Role, c.Phone = clip(c.Role, 120), clip(c.Phone, 48)
	if _, err := time.Parse(time.DateOnly, c.DateISO); err != nil {
		c.DateISO = ""
	}
	if c.Map != nil && (!finite(c.Map.Lat) || !finite(c.Map.Lon) || c.Map.Lat < -90 || c.Map.Lat > 90 || c.Map.Lon < -180 || c.Map.Lon > 180) {
		c.Map = nil
	}
	c.DressColors = cleanColors(c.DressColors)
	c.Program = cleanProgram(c.Program)
	c.Notes = cleanNotes(c.Notes)
	c.Photos = cleanPhotos(c.Photos)
	c.Socials = cleanURLs(c.Socials, 8)
	c.MenuSections = cleanMenu(c.MenuSections)
	return c
}

func preventInventedDetails(c templates.SiteContent, source string) templates.SiteContent {
	if !dateMention.MatchString(source) {
		c.Date, c.DateISO = "", ""
	}
	if !timeMention.MatchString(source) {
		c.Time = ""
	}
	if !addrMention.MatchString(source) {
		c.Address, c.Map = "", nil
	}
	if !phoneMention.MatchString(source) {
		c.Phone = ""
	}
	return c
}

func missingDetails(c templates.SiteContent) []string {
	var out []string
	if c.Title == "" {
		out = append(out, "имена или заголовок")
	}
	switch string(c.Kind) {
	case "wedding", "toi", "birthday", "kids", "event":
		if c.DateISO == "" {
			out = append(out, "точная дата")
		}
		if c.Venue == "" {
			out = append(out, "место")
		}
		if c.Address == "" {
			out = append(out, "адрес")
		}
	case "business-card":
		if c.Phone == "" {
			out = append(out, "телефон")
		}
	}
	return out
}

func cleanColors(in []string) []string {
	out := make([]string, 0, min(len(in), 8))
	for _, v := range in {
		v = strings.ToUpper(strings.TrimSpace(v))
		if hexColor.MatchString(v) && !contains(out, v) {
			out = append(out, v)
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}

func cleanProgram(in []templates.ProgramItem) []templates.ProgramItem {
	out := make([]templates.ProgramItem, 0, min(len(in), 24))
	for _, v := range in {
		v.Time, v.Title = clip(v.Time, 40), clip(v.Title, 180)
		if v.Title != "" {
			out = append(out, v)
		}
		if len(out) == 24 {
			break
		}
	}
	return out
}

func cleanNotes(in []templates.Note) []templates.Note {
	out := make([]templates.Note, 0, min(len(in), 12))
	for _, v := range in {
		v.Title, v.Text = clip(v.Title, 120), clip(v.Text, 900)
		if v.Title != "" && v.Text != "" {
			out = append(out, v)
		}
		if len(out) == 12 {
			break
		}
	}
	return out
}

func cleanPhotos(in []templates.Photo) []templates.Photo {
	out := make([]templates.Photo, 0, min(len(in), 15))
	for _, v := range in {
		v.URL = strings.TrimSpace(v.URL)
		// A photo is an opaque id generated after Ziz decoded a chat upload.
		// URLs (including data: and https:) can never become page images.
		if isPhotoID(v.URL) && !hasPhoto(out, v.URL) {
			out = append(out, templates.Photo{URL: v.URL, Alt: clip(v.Alt, 160)})
		}
		if len(out) == 15 {
			break
		}
	}
	return out
}

func hasPhoto(in []templates.Photo, id string) bool {
	for _, photo := range in {
		if photo.URL == id {
			return true
		}
	}
	return false
}

func cleanURLs(in []string, maximum int) []string {
	out := make([]string, 0, min(len(in), maximum))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if httpsURL(v) && !contains(out, v) {
			out = append(out, v)
		}
		if len(out) == maximum {
			break
		}
	}
	return out
}

func cleanMenu(in []templates.MenuSection) []templates.MenuSection {
	out := make([]templates.MenuSection, 0, min(len(in), 16))
	for _, section := range in {
		section.Title = clip(section.Title, 120)
		if section.Title == "" {
			continue
		}
		items := make([]templates.MenuItem, 0, min(len(section.Items), 40))
		for _, item := range section.Items {
			item.Name, item.Price, item.Note = clip(item.Name, 140), clip(item.Price, 48), clip(item.Note, 240)
			if item.Name != "" {
				items = append(items, item)
			}
			if len(items) == 40 {
				break
			}
		}
		if len(items) != 0 {
			section.Items = items
			out = append(out, section)
		}
		if len(out) == 16 {
			break
		}
	}
	return out
}

func httpsURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func contains(in []string, want string) bool {
	for _, v := range in {
		if v == want {
			return true
		}
	}
	return false
}

func validKind(k templates.Kind) bool {
	for _, known := range templates.Kinds {
		if known == k {
			return true
		}
	}
	return false
}

func kindNamed(name string) templates.Kind {
	for _, k := range templates.Kinds {
		if string(k) == name {
			return k
		}
	}
	return templates.Kinds[0]
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
