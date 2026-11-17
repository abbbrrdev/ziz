package web

import (
	_ "embed"
	"fmt"
	"net/http"
)

// privacyMarkdown is the privacy policy's source of truth. go:embed cannot
// reach outside this module (and deploy-server.sh ships only the compiled
// binary, never the docs/ tree — see deploy/deploy-server.sh), so the file
// lives here rather than at the repo-root docs/privacy.md it replaced:
// editing it still only takes a normal code change + redeploy, exactly like
// bumping ZIZ_PRIVACY_VERSION already requires.
//
//go:embed privacy.md
var privacyMarkdown string

const privacyPageTemplate = `<!doctype html><html lang="ru"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
body{font-family:-apple-system,system-ui,sans-serif;max-width:720px;margin:32px auto;padding:0 16px 48px;line-height:1.55;color:#1a1a1a}
h1{font-size:1.4rem} h2{font-size:1.15rem;margin-top:2rem} h3{font-size:1rem}
p,li{font-size:0.95rem}
ul{padding-left:1.2rem}
.table-wrap{overflow-x:auto;margin:1rem 0;-webkit-overflow-scrolling:touch}
table{border-collapse:collapse;width:100%%;font-size:0.85rem}
th,td{border:1px solid #ddd;padding:6px 10px;text-align:left;vertical-align:top;white-space:normal}
th{background:#f5f5f5}
</style>
</head><body>%s</body></html>`

func (s *Server) handlePrivacy(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, privacyPageTemplate, "Политика конфиденциальности Ziz", renderMarkdown(privacyMarkdown))
}
