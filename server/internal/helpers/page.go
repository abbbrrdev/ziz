package helpers

import (
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/i18n"
)

// RenderProgressPage renders the public, read-only /h/<slug> page: a
// self-contained HTML document (inline CSS, no external requests, no JS),
// an SVG bar chart of the last 14 days and the most recent journal entries.
// imageURL (og:image, see OGImageName/internal/ogimage — built by the
// caller, which knows the public host) may be empty, e.g. in a test. lang
// is the helper owner's store.User.Lang (see docs/tasks/52-i18n.md) — this
// page has no model in the loop, so it can't translate itself.
func RenderProgressPage(w io.Writer, h Helper, now time.Time, imageURL, lang string) error {
	style := styleFor(h.Kind)
	bars := last14Days(h, now, lang)
	hasEntries := false
	for _, b := range bars {
		if b.Count > 0 {
			hasEntries = true
			break
		}
	}
	streak := Streak(h, now)
	data := pageData{
		HTMLLang: lang, Name: h.Name, Icon: h.Icon, Goal: h.Goal, Paused: h.Paused, KindClass: style.class,
		ImageURL: imageURL, Streak: streak, StreakWord: i18n.TN(lang, "helpers.day_word", streak),
		InARow: i18n.T(lang, "helpers.in_a_row"), PausedBadge: i18n.T(lang, "helpers.paused_badge"),
		HasEntries: hasEntries, EmptyHint: emptyHintFor(h.Kind, lang), EmptyNotice: i18n.T(lang, "helpers.empty_entries"),
		Footer: i18n.T(lang, "helpers.footer"),
		Chart:  renderChartSVG(bars), Labels: barLabels(bars), Entries: recentEntries(h, 10),
	}
	return progressTmpl.Execute(w, data)
}

type pageData struct {
	HTMLLang, Name, Icon, Goal, KindClass, ImageURL string
	Paused, HasEntries                              bool
	Streak                                          int
	StreakWord, InARow, PausedBadge                  string
	EmptyHint, EmptyNotice, Footer                   string
	Chart                                            template.HTML
	Labels                                           []string
	Entries                                          []entryView
}

type kindStyle struct {
	class   string // CSS hook, see the <body> class in progressTmpl
	ogImage string // internal/ogimage asset name, see internal/app's /og/{name} route
}

func styleFor(k Kind) kindStyle {
	switch k {
	case Meal:
		return kindStyle{"k-meal", "helper-meal.png"}
	case Gym:
		return kindStyle{"k-gym", "helper-gym.png"}
	case Focus:
		return kindStyle{"k-focus", "helper-focus.png"}
	default:
		return kindStyle{"k-custom", "helper-custom.png"}
	}
}

// OGImageName is the internal/ogimage asset name (served at /og/<name>) for
// a helper's og:image — the icon matches the kind, the name/goal go in
// og:title/og:description instead, same as every other OG-preview page.
func OGImageName(k Kind) string { return styleFor(k).ogImage }

// emptyHintFor is shown instead of the chart when there isn't a single
// entry yet — one hint per kind, translated via internal/i18n.
func emptyHintFor(k Kind, lang string) string {
	switch k {
	case Meal:
		return i18n.T(lang, "helpers.kind_hint_meal")
	case Gym:
		return i18n.T(lang, "helpers.kind_hint_gym")
	case Focus:
		return i18n.T(lang, "helpers.kind_hint_focus")
	default:
		return i18n.T(lang, "helpers.kind_hint_custom")
	}
}

type bar struct {
	Label string // "Пн"
	Count int
}

type entryView struct {
	When string
	Text string
}

const chartHeight = 48

func last14Days(h Helper, now time.Time, lang string) []bar {
	counts := map[string]int{}
	for _, e := range h.Entries {
		counts[e.At.Format(time.DateOnly)]++
	}
	bars := make([]bar, 14)
	for i := range bars {
		day := now.AddDate(0, 0, i-13)
		bars[i] = bar{Label: weekdayLabel(day.Weekday(), lang), Count: counts[day.Format(time.DateOnly)]}
	}
	return bars
}

func barLabels(bars []bar) []string {
	out := make([]string, len(bars))
	for i, b := range bars {
		out[i] = b.Label
	}
	return out
}

// renderChartSVG builds the chart as a single trusted string: every value
// is a number this package computed itself, never text a person or the
// model supplied, so template.HTML here cannot carry an XSS payload. A
// baseline keeps a run of empty days reading as "zero", not as a missing
// chart, and every bar keeps a sliver visible so the row never goes blank.
func renderChartSVG(bars []bar) template.HTML {
	maxCount := 1
	for _, b := range bars {
		if b.Count > maxCount {
			maxCount = b.Count
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg width="100%%" height="%d" viewBox="0 0 140 %d" preserveAspectRatio="none">`, chartHeight, chartHeight)
	fmt.Fprintf(&sb, `<line x1="0" y1="%d" x2="140" y2="%d" stroke="currentColor" stroke-opacity="0.15"></line>`, chartHeight-1, chartHeight-1)
	for i, b := range bars {
		x := i*10 + 1
		barH := b.Count * (chartHeight - 4) / maxCount
		if b.Count > 0 && barH < 4 {
			barH = 4
		}
		if barH < 3 {
			barH = 3 // always a visible sliver, even at zero — never an invisible bar
		}
		opacity := "0.22"
		if b.Count > 0 {
			opacity = "1"
		}
		fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="7" height="%d" rx="2" fill="currentColor" opacity="%s"></rect>`,
			x, chartHeight-barH, barH, opacity)
	}
	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}

var weekdayKeys = [...]string{
	"helpers.weekday_sun", "helpers.weekday_mon", "helpers.weekday_tue", "helpers.weekday_wed",
	"helpers.weekday_thu", "helpers.weekday_fri", "helpers.weekday_sat",
}

func weekdayLabel(d time.Weekday, lang string) string {
	return i18n.T(lang, weekdayKeys[d])
}

func recentEntries(h Helper, limit int) []entryView {
	n := len(h.Entries)
	if n == 0 {
		return nil
	}
	start := max(0, n-limit)
	out := make([]entryView, 0, n-start)
	for i := n - 1; i >= start; i-- {
		e := h.Entries[i]
		out = append(out, entryView{When: e.At.Format("02.01 15:04"), Text: e.Text})
	}
	return out
}

var progressTmpl = template.Must(template.New("progress").Parse(`<!doctype html>
<html lang="{{.HTMLLang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Icon}} {{.Name}}</title>
<meta property="og:title" content="{{.Icon}} {{.Name}}">
<meta property="og:description" content="{{.Goal}}">
<meta property="og:type" content="website">
{{if .ImageURL}}<meta property="og:image" content="{{.ImageURL}}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">{{end}}
<style>
` + progressCSS + `
</style>
</head>
<body class="{{.KindClass}}">
<main>
{{if .Paused}}<div class="paused">{{.PausedBadge}}</div>{{end}}
<div class="head">
  <div class="icon-badge">{{.Icon}}</div>
  <div>
    <h1>{{.Name}}</h1>
    <p class="goal">{{.Goal}}</p>
  </div>
</div>
<div class="streak">
  <div class="streak-num">{{.Streak}}</div>
  <div class="streak-label">{{.StreakWord}}<br><span>{{.InARow}}</span></div>
</div>
{{if .HasEntries}}
<div class="chart">{{.Chart}}</div>
<div class="labels">{{range .Labels}}<span>{{.}}</span>{{end}}</div>
<ul class="entries">{{range .Entries}}<li><time>{{.When}}</time>{{.Text}}</li>{{end}}</ul>
{{else}}
<div class="empty">
  <p>{{.EmptyNotice}}</p>
  <p class="hint">{{.EmptyHint}}</p>
</div>
{{end}}
<footer><span class="mark" aria-hidden="true"></span>{{.Footer}}</footer>
</main>
</body>
</html>
`))

// progressCSS is shared with the "helper deleted" page below — kept as one
// constant so the two pages never drift into looking like different products.
const progressCSS = `:root{color-scheme:light dark;
  --bg:#fff;--fg:#17151f;--muted:#6b6b76;--card:#f5f5fa;--line:#eceaf4;--accent:#8b5cf6;--accent-ink:#fff}
body.k-meal{--accent:#f59e0b}
body.k-gym{--accent:#f43f5e}
body.k-focus{--accent:#6366f1}
body.k-custom{--accent:#8b5cf6}
@media (prefers-color-scheme:dark){
  :root{--bg:#121018;--fg:#f2f0fa;--muted:#9c98ac;--card:#1c1927;--line:#2a2638;--accent-ink:#121018}
  body.k-meal{--accent:#fbbf24}
  body.k-gym{--accent:#fb7185}
  body.k-focus{--accent:#818cf8}
  body.k-custom{--accent:#a78bfa}
}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif}
main{max-width:480px;margin:0 auto;padding:28px 18px 48px}
.paused{display:inline-flex;align-items:center;gap:4px;background:var(--card);color:var(--muted);font-size:12px;font-weight:600;
  border-radius:999px;padding:4px 10px;margin-bottom:16px}
.head{display:flex;align-items:center;gap:14px;margin-bottom:22px}
.icon-badge{flex:none;width:56px;height:56px;border-radius:16px;background:var(--accent);color:var(--accent-ink);
  display:flex;align-items:center;justify-content:center;font-size:28px}
h1{font-size:21px;margin:0 0 2px;letter-spacing:-0.01em}
.goal{color:var(--muted);margin:0;font-size:14px}
.streak{display:flex;align-items:baseline;gap:12px;background:var(--card);border-radius:16px;padding:18px 20px;margin-bottom:22px}
.streak-num{font-size:44px;font-weight:700;line-height:1;color:var(--accent);font-variant-numeric:tabular-nums}
.streak-label{font-size:15px;font-weight:600;line-height:1.25}
.streak-label span{display:block;font-size:12px;font-weight:400;color:var(--muted)}
.chart{background:var(--card);border-radius:14px;padding:12px 10px 8px;color:var(--accent)}
.labels{display:flex;gap:4px;font-size:10px;color:var(--muted);text-align:center;padding:4px 10px 0}
.labels span{flex:1}
.entries{margin:20px 0 0;list-style:none;padding:0}
.entries li{padding:12px 0;border-bottom:1px solid var(--line);font-size:14px}
.entries li:last-child{border-bottom:0}
.entries time{display:block;font-size:12px;color:var(--muted);margin-bottom:2px}
.empty{background:var(--card);border-radius:14px;padding:26px 20px;text-align:center}
.empty p{margin:0}
.empty p:first-child{font-weight:600}
.empty .hint{color:var(--muted);font-size:14px;margin-top:8px}
footer{margin-top:32px;font-size:12px;color:var(--muted);display:flex;align-items:center;gap:6px}
.mark{display:inline-block;width:16px;height:16px;flex:none;
  background-color:currentColor;
  -webkit-mask:url('data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 32 32%22%3E%3Cpath d=%22M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z%22/%3E%3Cpath d=%22M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z%22/%3E%3Cpath d=%22M12 20h8v2h-8v-2Z%22/%3E%3Cpath d=%22M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z%22/%3E%3C/svg%3E') center/contain no-repeat;
  mask:url('data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 32 32%22%3E%3Cpath d=%22M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z%22/%3E%3Cpath d=%22M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z%22/%3E%3Cpath d=%22M12 20h8v2h-8v-2Z%22/%3E%3Cpath d=%22M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z%22/%3E%3C/svg%3E') center/contain no-repeat}
`

// RenderDeletedPage renders the pretty 404 shown for an unknown or deleted
// /h/<slug> — "наш стиль" instead of a bare "404 page not found" (see
// internal/sites for the mini-site equivalent). There's no owner to read a
// Lang from here (the slug didn't resolve) — the caller passes a language
// guessed from the request's Accept-Language header instead.
func RenderDeletedPage(w io.Writer, lang string) error {
	data := deletedPageData{
		HTMLLang: lang,
		Title:    i18n.T(lang, "helpers.deleted_title"),
		Heading:  i18n.T(lang, "helpers.deleted_heading"),
		Body:     i18n.T(lang, "helpers.deleted_body"),
		Footer:   i18n.T(lang, "helpers.footer"),
	}
	return deletedTmpl.Execute(w, data)
}

type deletedPageData struct {
	HTMLLang, Title, Heading, Body, Footer string
}

var deletedTmpl = template.Must(template.New("deleted").Parse(`<!doctype html>
<html lang="{{.HTMLLang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
` + progressCSS + `
.gone{background:var(--card);border-radius:14px;padding:40px 24px;text-align:center;margin-top:12px}
.gone .big{font-size:40px;margin-bottom:6px}
.gone p{margin:6px 0 0;color:var(--muted);font-size:14px}
</style>
</head>
<body class="k-custom">
<main>
<div class="gone">
  <div class="big">🗑️</div>
  <h1>{{.Heading}}</h1>
  <p>{{.Body}}</p>
</div>
<footer><span class="mark" aria-hidden="true"></span>{{.Footer}}</footer>
</main>
</body>
</html>
`))
