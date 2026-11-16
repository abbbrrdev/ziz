// Package wikimedia finds a single licensed photo on Wikimedia Commons for
// задача 30b's pptx "image" slides — the only image source doc_generate is
// allowed to use (no general image search), and only files whose licence is
// public domain, CC0, or plain CC BY (never CC BY-SA or anything stricter —
// a caption can credit an author, but Ziz has no way to track or enforce a
// share-alike obligation on a generated .pptx file after it leaves Commons).
package wikimedia

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Image is one Commons file Ziz is allowed to embed, plus everything needed
// for an on-slide attribution caption.
type Image struct {
	Bytes       []byte
	MIME        string
	Title       string // e.g. "File:Full Moon Luc Viatour.jpg"
	Author      string
	License     string // short name, e.g. "CC BY-SA 4.0" never appears here — only allowed licences do
	Attribution string // ready-made "Автор: X. Лицензия: Y" for a caption's fine print
}

// Client talks to the public, keyless Commons API. Wikimedia's API etiquette
// policy requires a descriptive User-Agent identifying the application and
// a contact — see https://meta.wikimedia.org/wiki/User-Agent_policy.
type Client struct {
	APIBase   string // https://commons.wikimedia.org/w/api.php; overridable in tests
	HTTP      *http.Client
	UserAgent string
}

func New() *Client {
	return &Client{
		APIBase:   "https://commons.wikimedia.org/w/api.php",
		HTTP:      &http.Client{Timeout: 15 * time.Second},
		UserAgent: "Ziz-doc-generate/1.0 (https://github.com/rauan/ziz; non-commercial personal assistant)",
	}
}

// searchResponse mirrors just the fields this client reads from Commons'
// action=query generator=search response.
type searchResponse struct {
	Query struct {
		Pages map[string]struct {
			Title     string `json:"title"`
			ImageInfo []struct {
				URL         string `json:"url"`
				ThumbURL    string `json:"thumburl"`
				Mime        string `json:"mime"`
				ExtMetadata struct {
					LicenseShortName struct {
						Value string `json:"value"`
					} `json:"LicenseShortName"`
					Artist struct {
						Value string `json:"value"`
					} `json:"Artist"`
				} `json:"extmetadata"`
			} `json:"imageinfo"`
		} `json:"pages"`
	} `json:"query"`
}

// Search looks for one usable photo for query. ok=false (no error) means
// Commons had nothing suitably licensed — the caller should render the
// slide without a photo, not fail the document (задача 30b).
func (c *Client) Search(ctx context.Context, query string) (Image, bool, error) {
	u := fmt.Sprintf("%s?action=query&format=json&generator=search&gsrsearch=%s&gsrnamespace=6&gsrlimit=8"+
		"&prop=imageinfo&iiprop=url|mime|extmetadata&iiurlwidth=1024",
		c.APIBase, url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Image{}, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Image{}, false, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Image{}, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return Image{}, false, fmt.Errorf("wikimedia: %d: %s", resp.StatusCode, string(b))
	}
	var sr searchResponse
	if err := json.Unmarshal(b, &sr); err != nil {
		return Image{}, false, fmt.Errorf("wikimedia: decode: %w", err)
	}

	for _, page := range sr.Query.Pages {
		if len(page.ImageInfo) == 0 {
			continue
		}
		info := page.ImageInfo[0]
		license := strings.TrimSpace(info.ExtMetadata.LicenseShortName.Value)
		if !licenseAllowed(license) {
			continue
		}
		fileURL := info.ThumbURL
		if fileURL == "" {
			fileURL = info.URL
		}
		if fileURL == "" || !strings.HasPrefix(info.Mime, "image/") {
			continue
		}
		data, err := c.download(ctx, fileURL)
		if err != nil {
			continue // try the next candidate rather than failing the whole search
		}
		author := cleanArtist(info.ExtMetadata.Artist.Value)
		return Image{
			Bytes: data, MIME: info.Mime, Title: page.Title, Author: author, License: license,
			Attribution: attributionText(author, license),
		}, true, nil
	}
	return Image{}, false, nil
}

func (c *Client) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wikimedia: download %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

// licenseAllowed keeps задача 30b's rule literally: public domain, CC0 or
// plain CC BY — explicitly NOT CC BY-SA or anything with further conditions
// (NC, ND) that a generated document cannot track or honor.
func licenseAllowed(license string) bool {
	l := strings.ToLower(strings.TrimSpace(license))
	if l == "" {
		return false
	}
	if strings.Contains(l, "sa") || strings.Contains(l, "nc") || strings.Contains(l, "nd") {
		return false
	}
	if strings.Contains(l, "public domain") || strings.HasPrefix(l, "pd") || strings.HasPrefix(l, "pdm") {
		return true
	}
	if strings.HasPrefix(l, "cc0") {
		return true
	}
	if strings.HasPrefix(l, "cc by") {
		return true // already excluded "sa" above
	}
	return false
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// cleanArtist strips Commons' HTML-formatted Artist field (often a link or
// a <span> with the username) down to plain text for an on-slide caption.
func cleanArtist(raw string) string {
	s := htmlTagRe.ReplaceAllString(raw, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

func attributionText(author, license string) string {
	switch {
	case author != "" && license != "":
		return fmt.Sprintf("Автор: %s. Лицензия: %s (Wikimedia Commons)", author, license)
	case license != "":
		return fmt.Sprintf("Лицензия: %s (Wikimedia Commons)", license)
	default:
		return "Wikimedia Commons"
	}
}
