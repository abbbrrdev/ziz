package templates

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"strconv"
	"strings"
)

//go:embed base.html wedding.html toi.html birthday.html kids.html event.html businesscard.html menu.html
var pagesFS embed.FS

//go:embed base.css wedding.css toi.css birthday.css kids.css event.css businesscard.css menu.css
var cssFS embed.FS

var funcMap = template.FuncMap{
	"nl2p": nl2p,
}

var page = template.Must(template.New("base").Funcs(funcMap).ParseFS(pagesFS, "*.html"))

// entryTemplate maps each Kind to the top-level {{define}} in its .html
// file. Dispatch happens here, in Go, rather than via a dynamic
// {{template}} action in the templates themselves — html/template requires
// that action's name to be a literal string.
var entryTemplate = map[Kind]string{
	Wedding:      "page-wedding",
	Toi:          "page-toi",
	Birthday:     "page-birthday",
	Kids:         "page-kids",
	Event:        "page-event",
	BusinessCard: "page-business-card",
	Menu:         "page-menu",
}

// cssByKind is base.css plus the one palette/flourish file for each Kind,
// concatenated once at package init.
var cssByKind = buildCSS()

func buildCSS() map[Kind]string {
	read := func(name string) string {
		b, err := cssFS.ReadFile(name)
		if err != nil {
			panic("sites/templates: " + err.Error())
		}
		return string(b)
	}
	base := read("base.css")
	files := map[Kind]string{
		Wedding:      "wedding.css",
		Toi:          "toi.css",
		Birthday:     "birthday.css",
		Kids:         "kids.css",
		Event:        "event.css",
		BusinessCard: "businesscard.css",
		Menu:         "menu.css",
	}
	out := make(map[Kind]string, len(files))
	for k, f := range files {
		out[k] = base + "\n" + read(f)
	}
	return out
}

// view is the data every template sees: the raw content, resolved i18n
// labels, the inlined stylesheet and a couple of fields cheaper to compute
// once in Go than to repeat in the template language.
type view struct {
	C          SiteContent
	UI         UI
	CSS        template.CSS
	MapsURL    string
	LangAttr   string
	FirstPhoto string
}

func langAttr(l Lang) string {
	if l == LangKK {
		return "kk"
	}
	return "ru"
}

func mapsURL(m *Coordinates) string {
	if m == nil {
		return ""
	}
	return "https://maps.google.com/?q=" + strconv.FormatFloat(m.Lat, 'f', 6, 64) + "," + strconv.FormatFloat(m.Lon, 'f', 6, 64)
}

// Render writes the full HTML page for c to w. Unknown Kind is the only
// error case; an unknown/empty Theme silently falls back to
// DefaultTheme(c.Kind) since that's a far more common mistake (an edit that
// named a color the Kind doesn't ship) than something worth failing a
// background job over.
func Render(w io.Writer, c SiteContent) error {
	if !c.Kind.Valid() {
		return fmt.Errorf("sites/templates: unknown kind %q", c.Kind)
	}
	name, ok := entryTemplate[c.Kind]
	if !ok {
		return fmt.Errorf("sites/templates: no template wired for kind %q", c.Kind)
	}
	if !validTheme(c.Kind, c.Theme) {
		c.Theme = DefaultTheme(c.Kind)
	}
	var firstPhoto string
	if len(c.Photos) > 0 {
		firstPhoto = c.Photos[0].URL
	}
	v := view{
		C:          c,
		UI:         newUI(c.Lang),
		CSS:        template.CSS(cssByKind[c.Kind]),
		MapsURL:    mapsURL(c.Map),
		LangAttr:   langAttr(c.Lang),
		FirstPhoto: firstPhoto,
	}
	return page.ExecuteTemplate(w, name, v)
}

// RenderString is Render for callers that want the page as a string (tests,
// previews) instead of streaming it to an http.ResponseWriter.
func RenderString(c SiteContent) (string, error) {
	var b strings.Builder
	if err := Render(&b, c); err != nil {
		return "", err
	}
	return b.String(), nil
}

// nl2p turns freeform text (Qwen's "story" prose) into escaped <p>
// paragraphs, blank-line-separated, with single newlines inside a paragraph
// as <br>. It returns template.HTML — trusted content is fine here because
// every line is escaped by hand before being joined with the literal tags.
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
