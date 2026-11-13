package app

import (
	"net/http"
	"strings"

	"github.com/rauan/ziz/internal/ogimage"
)

// handleOGImage serves the pre-generated link-preview images OAuth start
// pages reference as og:image (see internal/ogimage, internal/web.Preview).
// The route is registered as "/og/{name}" (not "/og/{name}.png") because
// net/http's ServeMux wildcard must be the whole last path segment — it
// cannot carry a literal ".png" suffix in the same segment.
func (a *app) handleOGImage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(r.PathValue("name"), ".png")
	b, ok := ogimage.Asset(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}
