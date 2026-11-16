package app

import (
	"context"
	"net/http"
	"net/url"
	"path"

	"github.com/rauan/ziz/internal/docgen"
)

// registerDocsRoutes opens data/docs.json, wires /d/{token} and builds the
// agent.DocsActions implementation (задача 30) — this is the first point in
// startup where the full router (tg/wa/im channels) exists, same timing as
// newPhotoManager.
func (a *app) registerDocsRoutes(r router) error {
	if !a.cfg.Docs {
		return nil
	}
	if err := a.startDocStore(a.cfg); err != nil {
		return err
	}
	m := newDocManager(a, r, a.docStore)
	m.SetProgressNotify(func(ctx context.Context, owner, text string) {
		_ = r.Send(ctx, owner, text)
	})
	m.SetGenerate(newGenModels(a.cfg, a.log), newDocFactSearcher(a.mcpServers))
	a.agent.SetDocsActions(m)
	a.web.Handle("GET /d/{token}", a.handleDocDownload)
	return nil
}

// docDownloadCSP matches helperPageCSP's reasoning: a raw file download has
// no script, style or form of its own.
const docDownloadCSP = "default-src 'none'; base-uri 'none'; frame-ancestors 'none'"

func (a *app) handleDocDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", docDownloadCSP)
	w.Header().Set("Cache-Control", "no-store")
	token := r.PathValue("token")
	doc, data, err := a.docStore.GetByToken(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", docMimeType(doc.Kind))
	w.Header().Set("Content-Disposition", docContentDisposition(doc.Filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func docMimeType(kind docgen.Kind) string {
	switch kind {
	case docgen.Xlsx:
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case docgen.Docx:
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case docgen.Pptx:
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	default:
		return "application/octet-stream"
	}
}

// docContentDisposition carries the real (often Cyrillic) filename via the
// RFC 6266/5987 filename* extended parameter, with a plain-ASCII filename=
// fallback for the rare client that only understands that — same reasoning
// as internal/sites serving photos, just for a file the browser's own
// "Save as" dialog must label correctly.
func docContentDisposition(filename string) string {
	fallback := "document" + path.Ext(filename)
	return `attachment; filename="` + fallback + `"; filename*=UTF-8''` + url.PathEscape(filename)
}
