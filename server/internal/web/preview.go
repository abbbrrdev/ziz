package web

import (
	"html/template"
	"net/http"

	"github.com/rauan/ziz/internal/i18n"
)

// Preview is a self-contained, OG-tagged landing page shown instead of an
// immediate redirect for links Ziz sends in chat (e.g. OAuth start links):
// chat apps build their link preview from a GET on the URL itself, so that
// GET must render Ziz's own title/image rather than 302 straight to the
// destination — see internal/app/google.go and connector.go.
type Preview struct {
	// Lang is internal/i18n's code for <html lang>. Empty (the zero value
	// every pre-existing caller still gets) renders as "ru" — see
	// internal/i18n.Render — exactly this page's behavior before Lang
	// existed, so a caller that hasn't been updated to resolve a real one
	// (see docs/tasks/52-i18n.md's report) is unaffected.
	Lang           string
	Title          string        // <title> and og:title
	Description    string        // one line, og:description and visible text
	ImageURL       string        // absolute URL, og:image
	ImageWidth     int           // og:image:width
	ImageHeight    int           // og:image:height
	ButtonLabel    string        // visible button text
	TargetURL      string        // button href and meta-refresh target
	FormPost       bool          // submit a user gesture instead of prefetching the target
	NoAutoRedirect bool          // keep the landing page visible (e.g. download pages)
	Note           template.HTML // optional extra paragraph of trusted HTML
}

var previewTmpl = template.Must(template.New("preview").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:site_name" content="Ziz">
<meta property="og:image" content="{{.ImageURL}}">
<meta property="og:image:width" content="{{.ImageWidth}}">
<meta property="og:image:height" content="{{.ImageHeight}}">
<meta name="twitter:card" content="summary_large_image">
{{if not .NoAutoRedirect}}<meta http-equiv="refresh" content="0;url={{.TargetURL}}">{{end}}
<style>
body{font-family:-apple-system,system-ui,sans-serif;max-width:480px;margin:18vh auto 0;padding:0 24px;text-align:center;color:#15142a}
p{line-height:1.6;color:#55536e}
a.btn,button.btn{display:inline-block;margin-top:24px;padding:13px 28px;border-radius:100px;background:#15142a;color:#fff;text-decoration:none;font-weight:600;border:0;font-size:inherit;cursor:pointer}
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<p>{{.Description}}</p>
{{.Note}}
<p>{{if .FormPost}}<form method="post" action="{{.TargetURL}}"><button class="btn" type="submit">{{.ButtonLabel}}</button></form>{{else}}<a class="btn" href="{{.TargetURL}}">{{.ButtonLabel}}</a>{{end}}</p>
</body>
</html>`))

// WritePreview renders p. CSP matches the mini-sites pages (internal/sites):
// no scripts, no externally-fetched resources, inline styles only.
func WritePreview(w http.ResponseWriter, p Preview) {
	p.Lang = i18n.Render(p.Lang)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = previewTmpl.Execute(w, p)
}
