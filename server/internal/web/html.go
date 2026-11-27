package web

import (
	"html/template"
	"net/http"
)

const defaultCSP = "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html><html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title></head>
<body style="font-family:-apple-system,system-ui,sans-serif;max-width:640px;margin:48px auto;padding:0 16px;line-height:1.5">
<h1>{{.Title}}</h1>{{.Body}}</body></html>`))

type pageData struct {
	Lang, Title string
	Body        any
}

func renderHTML(w http.ResponseWriter, status int, lang, title, body string, trusted bool) {
	var content any = body
	if trusted {
		content = template.HTML(body)
	} // WriteHTML is for explicitly trusted markup only.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pageTemplate.Execute(w, pageData{Lang: lang, Title: title, Body: content})
}

// WriteMessage renders plain text with contextual HTML escaping.
func WriteMessage(w http.ResponseWriter, status int, lang, title, message string) {
	renderHTML(w, status, lang, title, message, false)
}
