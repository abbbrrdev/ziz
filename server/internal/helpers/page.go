package helpers

import (
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"
)

// RenderProgressPage renders the public, read-only /h/<slug> page: a
// self-contained HTML document (inline CSS, no external requests, no JS),
// an SVG bar chart of the last 14 days and the most recent journal entries.
// Modelled on internal/sites' /i/<slug> but much simpler — one page shape
// for every kind, since there is nothing here to pick a design for.
func RenderProgressPage(w io.Writer, h Helper, now time.Time) error {
	bars := last14Days(h, now)
	data := pageData{
		Name: h.Name, Icon: h.Icon, Goal: h.Goal, Paused: h.Paused,
		Streak: Streak(h, now), Chart: renderChartSVG(bars),
		Labels: barLabels(bars), Entries: recentEntries(h, 10),
	}
	return progressTmpl.Execute(w, data)
}

type pageData struct {
	Name, Icon, Goal string
	Paused           bool
	Streak           int
	Chart            template.HTML
	Labels           []string
	Entries          []entryView
}

type bar struct {
	Label string // "Пн"
	Count int
}

type entryView struct {
	When string
	Text string
}

const chartHeight = 40

func last14Days(h Helper, now time.Time) []bar {
	counts := map[string]int{}
	for _, e := range h.Entries {
		counts[e.At.Format(time.DateOnly)]++
	}
	bars := make([]bar, 14)
	for i := range bars {
		day := now.AddDate(0, 0, i-13)
		bars[i] = bar{Label: weekdayRu(day.Weekday()), Count: counts[day.Format(time.DateOnly)]}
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
// model supplied, so template.HTML here cannot carry an XSS payload.
func renderChartSVG(bars []bar) template.HTML {
	maxCount := 1
	for _, b := range bars {
		if b.Count > maxCount {
			maxCount = b.Count
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg width="100%%" height="%d" viewBox="0 0 140 %d" preserveAspectRatio="none">`, chartHeight, chartHeight)
	for i, b := range bars {
		x := i * 10
		barH := b.Count * chartHeight / maxCount
		if b.Count > 0 && barH == 0 {
			barH = 2
		}
		opacity := "0.25"
		if b.Count > 0 {
			opacity = "1"
		}
		fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="7" height="%d" rx="1.5" fill="currentColor" opacity="%s"></rect>`,
			x, chartHeight-barH, barH, opacity)
	}
	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}

func weekdayRu(d time.Weekday) string {
	return [...]string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}[d]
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
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Icon}} {{.Name}}</title>
<meta property="og:title" content="{{.Icon}} {{.Name}}">
<meta property="og:description" content="{{.Goal}}">
<meta property="og:type" content="website">
<style>
  :root{color-scheme:light dark;--bg:#fff;--fg:#1a1a1a;--muted:#6b6b6b;--card:#f5f5f5}
  @media (prefers-color-scheme:dark){:root{--bg:#121212;--fg:#f0f0f0;--muted:#9a9a9a;--card:#1e1e1e}}
  *{box-sizing:border-box}
  body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif}
  main{max-width:480px;margin:0 auto;padding:24px 16px 48px}
  h1{font-size:22px;margin:0 0 4px}
  .goal{color:var(--muted);margin:0 0 20px}
  .paused{display:inline-block;background:#f59e0b;color:#1a1a1a;font-size:12px;border-radius:6px;padding:2px 8px;margin-bottom:12px}
  .streak{font-size:40px;font-weight:700;margin:0}
  .streak small{font-size:14px;font-weight:400;color:var(--muted)}
  .chart{background:var(--card);border-radius:8px;padding:10px;margin:20px 0 6px}
  .labels{display:flex;gap:4px;font-size:10px;color:var(--muted);text-align:center;padding:0 10px}
  .labels span{flex:1}
  .entries{margin-top:28px;list-style:none;padding:0}
  .entries li{padding:10px 0;border-bottom:1px solid var(--card)}
  .entries time{display:block;font-size:12px;color:var(--muted)}
  footer{margin-top:32px;font-size:12px;color:var(--muted)}
</style>
</head>
<body>
<main>
{{if .Paused}}<div class="paused">на паузе</div>{{end}}
<h1>{{.Icon}} {{.Name}}</h1>
<p class="goal">{{.Goal}}</p>
<p class="streak">{{.Streak}} <small>дней подряд</small></p>
<div class="chart">{{.Chart}}</div>
<div class="labels">{{range .Labels}}<span>{{.}}</span>{{end}}</div>
{{if .Entries}}<ul class="entries">{{range .Entries}}<li><time>{{.When}}</time>{{.Text}}</li>{{end}}</ul>{{else}}<p class="goal">Пока нет записей.</p>{{end}}
<footer>Ziz · мини-помощник</footer>
</main>
</body>
</html>
`))
