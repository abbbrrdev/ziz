package browserbase

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/netguard"
	"github.com/rauan/ziz/internal/watch"
)

var (
	fetchScripts = regexp.MustCompile(`(?is)<(script|style|noscript)\b[^>]*>.*?</(script|style|noscript)\s*>`)
	fetchTags    = regexp.MustCompile(`(?s)<[^>]*>`)
	fetchSpaces  = regexp.MustCompile(`[ \t\r\n]+`)
)

func (m *Manager) fetchPublicPage(ctx context.Context, site string) (string, error) {
	client := netguard.NewHTTPClient(15 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return m.fetchPublic(ctx, client, site, netguard.ValidateHTTPSURL)
}

// Each redirect is handled explicitly so both domain policy and robots.txt
// are checked before contacting its target. The guarded transport resolves
// and checks the destination again at dial time.
func (m *Manager) fetchPublic(ctx context.Context, client *http.Client, site string, validate func(context.Context, string) error) (string, error) {
	for redirects := 0; redirects <= 5; redirects++ {
		checked, err := checkURL(site, m.deny)
		if err != nil {
			return "", err
		}
		if err := validate(ctx, checked); err != nil {
			return "", err
		}
		ok, reason, err := m.access(ctx, checked)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New(reason)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, checked, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", watch.UserAgent)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			location := resp.Header.Get("Location")
			resp.Body.Close()
			u, err := url.Parse(location)
			if err != nil || location == "" {
				return "", errors.New("неверный redirect")
			}
			site = req.URL.ResolveReference(u).String()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return "", fmt.Errorf("страница вернула HTTP %d", resp.StatusCode)
		}
		contentType := resp.Header.Get("Content-Type")
		if contentType != "" && !strings.Contains(contentType, "html") && !strings.HasPrefix(contentType, "text/") {
			resp.Body.Close()
			return "", errors.New("страница не текстовая")
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if err != nil {
			return "", err
		}
		text := fetchScripts.ReplaceAllString(string(raw), " ")
		text = html.UnescapeString(fetchTags.ReplaceAllString(text, " "))
		text = strings.TrimSpace(fetchSpaces.ReplaceAllString(text, " "))
		if text == "" {
			return "", errors.New("страница не содержит читаемого текста")
		}
		return text, nil
	}
	return "", errors.New("слишком много redirect")
}
