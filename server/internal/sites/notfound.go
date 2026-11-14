package sites

import (
	"html/template"
	"net/http"
)

// writeNotFound renders the pretty 404 for an unknown /i/<slug> — "наш
// стиль", not a bare "404 page not found". Used for every path ServeHTTP
// already treated as not-found (including a POST to a known non-RSVP site —
// that case must stay indistinguishable from an unknown slug to scanners,
// so it renders this same page too, not a different one).
func writeNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	_ = notFoundTmpl.Execute(w, nil)
}

var notFoundTmpl = template.Must(template.New("site-not-found").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Страница не найдена</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--fg:#17151f;--muted:#6b6b76;--card:#f5f5fa}
@media (prefers-color-scheme:dark){:root{--bg:#121018;--fg:#f2f0fa;--muted:#9c98ac;--card:#1c1927}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif}
main{max-width:480px;margin:0 auto;padding:28px 18px 48px}
.gone{background:var(--card);border-radius:14px;padding:40px 24px;text-align:center;margin-top:12px}
.gone .big{font-size:40px;margin-bottom:6px}
h1{font-size:20px;margin:0}
.gone p{margin:6px 0 0;color:var(--muted);font-size:14px}
footer{margin-top:32px;font-size:12px;color:var(--muted);display:flex;align-items:center;justify-content:center;gap:6px}
.mark{display:inline-block;width:16px;height:16px;flex:none;background-color:currentColor;
  -webkit-mask:url('data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 32 32%22%3E%3Cpath d=%22M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z%22/%3E%3Cpath d=%22M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z%22/%3E%3Cpath d=%22M12 20h8v2h-8v-2Z%22/%3E%3Cpath d=%22M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z%22/%3E%3C/svg%3E') center/contain no-repeat;
  mask:url('data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 32 32%22%3E%3Cpath d=%22M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z%22/%3E%3Cpath d=%22M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z%22/%3E%3Cpath d=%22M12 20h8v2h-8v-2Z%22/%3E%3Cpath d=%22M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z%22/%3E%3C/svg%3E') center/contain no-repeat}
</style>
</head>
<body>
<main>
<div class="gone">
  <div class="big">🔎</div>
  <h1>Эта страница не найдена</h1>
  <p>Ссылка устарела или набрана неточно — спроси в чате с Ziz новую.</p>
</div>
<footer><span class="mark" aria-hidden="true"></span>Ziz · мини-сайты</footer>
</main>
</body>
</html>
`))
