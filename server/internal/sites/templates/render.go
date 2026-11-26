package templates

import (
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"strconv"
	"strings"
)

//go:embed *.html
var pagesFS embed.FS

//go:embed *.css
var cssFS embed.FS

// fontsFS holds subsetted WOFF2 fonts (Latin + Cyrillic incl. Kazakh letters + ₸), OFL-licensed —
// see fonts/OFL.txt. Each page inlines only the families its Kind uses, so the HTML stays a
// single self-contained file with no requests to third-party font servers.
//
//go:embed fonts/*.woff2
var fontsFS embed.FS

var funcMap = template.FuncMap{
	"nl2p":        nl2p,
	"telURL":      telURL,
	"waURL":       waURL,
	"socialURL":   socialURL,
	"socialLabel": socialLabel,
	"initial":     initial,
	"icon":        icon,
	"programIcon": programIcon,
	"firstUpper":  firstUpper,
}

var page = template.Must(template.New("base").Funcs(funcMap).ParseFS(pagesFS, "*.html"))

// entryTemplate maps each Kind to the top-level {{define}} in its .html file. Dispatch happens
// here, in Go, because html/template requires {{template}} names to be literal strings.
var entryTemplate = map[Kind]string{
	Wedding:      "page-wedding",
	Toi:          "page-toi",
	Birthday:     "page-birthday",
	Kids:         "page-kids",
	Event:        "page-event",
	BusinessCard: "page-business-card",
	Menu:         "page-menu",
	Meetup:       "page-meetup",
}

// fontFace describes one embedded family: CSS family name, file, weight range, style.
type fontFace struct {
	family, file, weight, style string
}

var (
	fCormorant       = fontFace{"Z Cormorant", "cormorant", "500 600", "normal"}
	fCormorantItalic = fontFace{"Z Cormorant", "cormorant-italic", "400 500", "italic"}
	fYeseva          = fontFace{"Z Yeseva", "yeseva", "400", "normal"}
	fYsabeau         = fontFace{"Z Ysabeau", "ysabeau", "400 600", "normal"}
	fRubik           = fontFace{"Z Rubik", "rubik", "400 800", "normal"}
	fNunito          = fontFace{"Z Nunito", "nunito", "600 900", "normal"}
	fOswald          = fontFace{"Z Oswald", "oswald", "500 700", "normal"}
	fGolos           = fontFace{"Z Golos", "golos", "400 600", "normal"}
	fOnest           = fontFace{"Z Onest", "onest", "400 700", "normal"}
	fForum           = fontFace{"Z Forum", "forum", "400", "normal"}
	fBadScript       = fontFace{"Z Script", "badscript", "400", "normal"}
	fPlayfair        = fontFace{"Z Playfair", "playfair", "400 700", "normal"}
	fPlayfairItalic  = fontFace{"Z Playfair", "playfair-italic", "400 500", "italic"}
	fPlexMono        = fontFace{"Z Mono", "plexmono", "400", "normal"}
	fCaveat          = fontFace{"Z Hand", "caveat", "600", "normal"}
	fAlice           = fontFace{"Z Alice", "alice", "400", "normal"}
)

// styleFonts / styleCSS describe the non-classic designs, keyed "kind/style".
var styleFonts = map[string][]fontFace{
	"wedding/bordeaux":   {fBadScript, fCormorant},
	"wedding/editorial":  {fPlayfair, fPlayfairItalic, fBadScript},
	"wedding/scrapbook":  {fPlexMono, fBadScript, fCormorant},
	"wedding/sketch":     {fCaveat, fAlice},
	"wedding/noir":       {fPlayfair, fPlayfairItalic},
	"wedding/harlequin":  {fYeseva, fCormorant},
	"wedding/powder":     {fCormorantItalic, fAlice},
	"wedding/olive":      {fYsabeau, fGolos},
	"wedding/sweetheart": {fNunito, fRubik},
	"wedding/film":       {fOswald, fGolos},
	"wedding/gala":       {fForum, fCormorant},
	"wedding/voyage":     {fOswald, fPlexMono},
}

var fontsByKind = map[Kind][]fontFace{
	Wedding:      {fCormorant, fCormorantItalic},
	Toi:          {fYeseva, fYsabeau},
	Birthday:     {fRubik},
	Kids:         {fNunito},
	Event:        {fOswald, fGolos},
	BusinessCard: {fOnest},
	Menu:         {fForum, fGolos},
	Meetup:       {fOnest},
}

var cssFiles = map[Kind]string{
	Wedding:      "wedding.css",
	Toi:          "toi.css",
	Birthday:     "birthday.css",
	Kids:         "kids.css",
	Event:        "event.css",
	BusinessCard: "businesscard.css",
	Menu:         "menu.css",
	Meetup:       "meetup.css",
}

// cssByKey is @font-face rules + base.css + the design's stylesheet, keyed "kind/style",
// built once at init. Classic files are named after the Kind; styles are "<kind>-<style>.css".
var cssByKey = buildCSS()

func styleKey(k Kind, style string) string {
	if style == "" {
		style = StyleClassic
	}
	return string(k) + "/" + style
}

func buildCSS() map[string]string {
	read := func(fs embed.FS, name string) []byte {
		b, err := fs.ReadFile(name)
		if err != nil {
			panic("sites/templates: " + err.Error())
		}
		return b
	}
	base := string(read(cssFS, "base.css"))
	build := func(fonts []fontFace, file string) string {
		var b strings.Builder
		for _, ff := range fonts {
			data := base64.StdEncoding.EncodeToString(read(fontsFS, "fonts/"+ff.file+".woff2"))
			fmt.Fprintf(&b, "@font-face{font-family:%q;src:url(data:font/woff2;base64,%s) format(\"woff2\");font-weight:%s;font-style:%s;font-display:swap}\n",
				ff.family, data, ff.weight, ff.style)
		}
		b.WriteString(base)
		b.WriteString("\n")
		b.Write(read(cssFS, file))
		return b.String()
	}
	out := map[string]string{}
	for k, f := range cssFiles {
		out[styleKey(k, StyleClassic)] = build(fontsByKind[k], f)
	}
	for k, list := range styles {
		for _, st := range list {
			key := styleKey(k, st.Name)
			out[key] = build(styleFonts[key], string(k)+"-"+st.Name+".css")
		}
	}
	return out
}

// view is the data every template sees: the raw content, resolved i18n labels, the inlined
// stylesheet and a few fields cheaper to compute once in Go than in the template language.
type view struct {
	C          SiteContent
	UI         UI
	CSS        template.CSS
	MapsURL    string // Google Maps
	TwoGISURL  string // 2GIS — the map most people in Kazakhstan actually use
	LangAttr   string
	FirstPhoto string
	Hero       *Photo  // first photo, shown large in the hero
	MorePhotos []Photo // the rest, shown in the gallery

	Cal       *Calendar  // month grid when DateISO is set
	DP        *DateParts // DateISO as big numerals
	Countdown string     // RFC 3339 target for the countdown, "" without DateISO
	Names     Names      // Title split into the two names, if it is a couple
	Monogram  string     // "А&А"
	Colors    []string   // validated DressColors
}

func langAttr(l Lang) string {
	if l == LangKK {
		return "kk"
	}
	return "ru"
}

func coords(m *Coordinates) (lat, lon string) {
	return strconv.FormatFloat(m.Lat, 'f', 6, 64), strconv.FormatFloat(m.Lon, 'f', 6, 64)
}

func mapsURL(m *Coordinates) string {
	if m == nil {
		return ""
	}
	lat, lon := coords(m)
	return "https://maps.google.com/?q=" + lat + "," + lon
}

func twoGISURL(m *Coordinates) string {
	if m == nil {
		return ""
	}
	lat, lon := coords(m)
	return "https://2gis.kz/geo/" + lon + "," + lat
}

// Render writes the full HTML page for c to w. Unknown Kind is the only error case; an
// unknown/empty Theme silently falls back to DefaultTheme(c.Kind) since that's a far more
// common mistake (an edit that named a color the Kind doesn't ship) than a reason to fail.
func Render(w io.Writer, c SiteContent) error {
	if !c.Kind.Valid() {
		return fmt.Errorf("sites/templates: unknown kind %q", c.Kind)
	}
	name, ok := entryTemplate[c.Kind]
	if !ok {
		return fmt.Errorf("sites/templates: no template wired for kind %q", c.Kind)
	}
	if c.Style == "" || !validStyle(c.Kind, c.Style) {
		c.Style = StyleClassic
	}
	if c.Style != StyleClassic {
		name += "-" + c.Style
	}
	if !validTheme(c.Kind, c.Style, c.Theme) {
		c.Theme = ThemesFor(c.Kind, c.Style)[0]
	}
	v := view{
		C:         c,
		UI:        newUI(c.Lang),
		CSS:       template.CSS(cssByKey[styleKey(c.Kind, c.Style)]),
		MapsURL:   mapsURL(c.Map),
		TwoGISURL: twoGISURL(c.Map),
		LangAttr:  langAttr(c.Lang),
		Cal:       newCalendar(c.DateISO, c.Lang),
		DP:        dateParts(c.DateISO),
		Countdown: countdownTarget(c.DateISO, c.Time),
		Names:     splitNames(c.Title),
		Monogram:  monogram(c.Title),
		Colors:    cleanColors(c.DressColors),
	}
	if len(c.Photos) > 0 {
		v.FirstPhoto = c.Photos[0].URL
		v.Hero = &c.Photos[0]
		v.MorePhotos = c.Photos[1:]
	}
	return page.ExecuteTemplate(w, name, v)
}

// RenderString is Render for callers that want the page as a string (tests, previews).
func RenderString(c SiteContent) (string, error) {
	var b strings.Builder
	if err := Render(&b, c); err != nil {
		return "", err
	}
	return b.String(), nil
}

// nl2p turns freeform text (Qwen's "story" prose) into escaped <p> paragraphs,
// blank-line-separated, with single newlines inside a paragraph as <br>. Every line is
// escaped by hand before being joined with the literal tags, so template.HTML is safe here.
func nl2p(s string) template.HTML {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	paras := strings.Split(strings.TrimSpace(s), "\n\n")
	var b strings.Builder
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		lines := strings.Split(p, "\n")
		for i, l := range lines {
			lines[i] = template.HTMLEscapeString(l)
		}
		b.WriteString("<p>")
		b.WriteString(strings.Join(lines, "<br>"))
		b.WriteString("</p>")
	}
	return template.HTML(b.String())
}
