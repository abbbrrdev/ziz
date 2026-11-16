package research

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/watch"
)

const (
	maxPageBytes = 2 << 20 // raw HTML read cap
	maxPageChars = 6000    // extracted text cap per page — keeps prompts small
)

// pageClient fetches and extracts readable text from a web page — no
// library, just stdlib regexp/html (задача 34 explicitly needs full page
// text, not just search-result snippets; there is no existing "fetch a URL,
// get readable text" helper anywhere else in this codebase, confirmed
// before writing this).
type pageClient struct {
	HTTP *http.Client
}

func newPageClient() *pageClient {
	return &pageClient{HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// fetchPage downloads rawURL and returns its extracted text, or ok=false
// (never an error for a policy refusal) when robots.txt/ToS forbids it or
// the page isn't readable — задача 34's "уважать robots.txt/ToS, как везде
// в проекте" reuses internal/watch's existing checker (already used for RSS
// polling) rather than a new one.
func (c *pageClient) fetchPage(ctx context.Context, rawURL string) (text string, ok bool, reason string, err error) {
	allowed, why, err := watch.CheckAccess(ctx, c.HTTP, rawURL)
	if err != nil {
		return "", false, "", err
	}
	if !allowed {
		return "", false, why, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", false, "", err
	}
	req.Header.Set("User-Agent", watch.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", false, "не удалось загрузить страницу", nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Sprintf("страница вернула %d", resp.StatusCode), nil
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") && !strings.Contains(ct, "text") {
		return "", false, "не текстовая страница", nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return "", false, "", err
	}
	text = extractText(string(raw))
	if strings.TrimSpace(text) == "" {
		return "", false, "страница не содержит читаемого текста", nil
	}
	return text, true, "", nil
}

var (
	scriptRe = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	styleRe  = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	spacesRe = regexp.MustCompile(`[ \t\r\n]+`)
)

// extractText is a deliberately simple HTML→text reduction: drop script/
// style blocks, strip every remaining tag, decode entities, collapse
// whitespace. It is not a readability engine — just enough to feed an LLM
// a page's visible words for задача 34's citations.
func extractText(rawHTML string) string {
	s := scriptRe.ReplaceAllString(rawHTML, " ")
	s = styleRe.ReplaceAllString(s, " ")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = spacesRe.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxPageChars {
		s = string(r[:maxPageChars])
	}
	return s
}
