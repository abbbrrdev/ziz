// Package chainsite reads branch addresses and phones from a chain's own
// website («Контакты»/«Адреса»), respecting robots.txt, cached for 7 days.
// Map services (2gis.kz, yandex maps) and social networks are never
// fetched: their terms forbid scraping.
package chainsite

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/watch"
)

// TTL is how long a site's addresses are trusted.
const TTL = 7 * 24 * time.Hour

// contactPaths are tried after the page the directory links to.
var contactPaths = []string{"/contacts", "/kontakty", "/contact", "/adresa", "/addresses", "/shops", "/magaziny"}

// forbidden hosts (suffixes): maps and social networks — no scraping.
var forbidden = []string{"2gis.", "yandex.", "google.", "instagram.com", "facebook.com", "vk.com", "t.me", "wa.me", "tiktok.com", "kaspi.kz"}

// Entry is one address found on the site with the phones next to it.
type Entry struct {
	Address string   `json:"address"`
	Street  string   `json:"street"` // comparable street key, see StreetKey
	Phones  []string `json:"phones,omitempty"`
}

type cached struct {
	At      time.Time `json:"at"`
	Entries []Entry   `json:"entries"`
}

// Client fetches and caches. Path is the cache file ("" = memory only).
type Client struct {
	HTTP     *http.Client
	Path     string
	Now      func() time.Time
	MaxPages int

	mu    sync.Mutex
	cache map[string]cached
}

func New(path string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 8 * time.Second}, Path: path, Now: time.Now, MaxPages: 4}
}

// Allowed reports whether site is a chain's own website Ziz may read.
func Allowed(site string) bool {
	u, err := url.Parse(strings.TrimSpace(site))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, f := range forbidden {
		if strings.Contains(host, f) {
			return false
		}
	}
	return true
}

// Addresses returns the addresses listed on site (cached 7 days, also when
// none were found). A refused robots.txt or an unreadable site gives nil.
func (c *Client) Addresses(ctx context.Context, site string) []Entry {
	if c == nil || !Allowed(site) {
		return nil
	}
	u, _ := url.Parse(strings.TrimSpace(site))
	if u.Path == "" {
		u.Path = "/" // robots.txt rules match paths; «Disallow: /» must cover the bare host
	}
	key := strings.ToLower(u.Hostname())
	c.mu.Lock()
	c.load()
	if e, ok := c.cache[key]; ok && c.Now().Sub(e.At) < TTL {
		c.mu.Unlock()
		return e.Entries
	}
	c.mu.Unlock()

	pages := []string{u.String()}
	for _, p := range contactPaths {
		pages = append(pages, u.Scheme+"://"+u.Host+p)
	}
	var found []Entry
	for i, page := range pages {
		if i >= max(c.MaxPages, 1) || ctx.Err() != nil {
			break
		}
		text, ok := c.fetch(ctx, page)
		if !ok {
			continue
		}
		if found = Extract(text); len(found) > 0 {
			break
		}
	}
	c.mu.Lock()
	c.cache[key] = cached{At: c.Now(), Entries: found}
	c.save()
	c.mu.Unlock()
	return found
}

func (c *Client) fetch(ctx context.Context, page string) (string, bool) {
	if ok, _, err := watch.CheckAccess(ctx, c.HTTP, page); err != nil || !ok {
		return "", false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", watch.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", false
	}
	return pageText(string(raw)), true
}

func (c *Client) load() {
	if c.cache != nil {
		return
	}
	c.cache = map[string]cached{}
	if c.Path == "" {
		return
	}
	if b, err := os.ReadFile(c.Path); err == nil {
		_ = json.Unmarshal(b, &c.cache)
	}
}

func (c *Client) save() {
	if c.Path == "" {
		return
	}
	for k, v := range c.cache {
		if c.Now().Sub(v.At) >= TTL {
			delete(c.cache, k)
		}
	}
	b, err := json.Marshal(c.cache)
	if err != nil {
		return
	}
	tmp := c.Path + ".tmp"
	if os.MkdirAll(filepath.Dir(c.Path), 0o700) == nil && os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.Path)
	}
}

var (
	scriptRe = regexp.MustCompile(`(?is)<(script|style|noscript)[^>]*>.*?</(script|style|noscript)>`)
	blockRe  = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/tr|/h\d)[^>]*>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe  = regexp.MustCompile(`[ \t\r\f\v]+`)
)

// pageText keeps line breaks at block tags, so one branch stays one line.
func pageText(raw string) string {
	s := scriptRe.ReplaceAllString(raw, " ")
	s = blockRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return spaceRe.ReplaceAllString(s, " ")
}

var (
	// «пр. Мангилик Ел, 55», «ул. Кенесары 40/1», «мкр. Самал-2, д. 58»
	addrRe = regexp.MustCompile(`(?i)(?:пр-т|пр\.|проспект|ул\.|улица|мкр\.?|микрорайон|бул\.|бульвар|шоссе|пер\.|переулок)\s*[\p{L}][\p{L}\-\.' ]{1,40}?,?\s*(?:д\.\s*|дом\s*)?\d+[\p{L}]?(?:/\d+)?`)
	// «Мәңгілік Ел даңғылы, 55», «Кенесары көшесі 40»
	addrKzRe = regexp.MustCompile(`(?i)[\p{L}][\p{L}\-' ]{1,30}\s(?:даңғылы|көшесі)\s*,?\s*\d+[\p{L}]?(?:/\d+)?`)
	phoneRe  = regexp.MustCompile(`(?:\+7|\b8)[\s\-(]*\d{3}[\s\-)]*\d{3}[\s\-]*\d{2}[\s\-]*\d{2}`)
)

// Extract finds addresses in page text, each with the phones that follow
// it before the next address (within 200 characters).
func Extract(text string) []Entry {
	locs := append(addrRe.FindAllStringIndex(text, -1), addrKzRe.FindAllStringIndex(text, -1)...)
	sortLocs(locs)
	var out []Entry
	seen := map[string]bool{}
	for i, l := range locs {
		if i > 0 && l[0] < locs[i-1][1] {
			continue // overlapping matches of the two patterns
		}
		addr := strings.Trim(strings.Join(strings.Fields(text[l[0]:l[1]]), " "), " ,")
		end := min(l[1]+200, len(text))
		if i+1 < len(locs) {
			end = min(end, locs[i+1][0])
		}
		e := Entry{Address: addr, Street: StreetKey(addr)}
		for _, p := range phoneRe.FindAllString(text[l[1]:end], -1) {
			if ph := places.Phone(p); ph != "" {
				e.Phones = append(e.Phones, ph)
			}
		}
		if e.Street == "" || seen[strings.ToLower(addr)] {
			continue
		}
		seen[strings.ToLower(addr)] = true
		out = append(out, e)
		if len(out) >= 50 {
			break
		}
	}
	return out
}

func sortLocs(l [][]int) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j][0] < l[j-1][0]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}
