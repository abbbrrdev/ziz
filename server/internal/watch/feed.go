package watch

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// maxFeedBytes caps how much of a feed response is read — a well-behaved
// RSS/Atom feed is a few hundred KB at most; anything beyond that is either
// not a feed or not worth parsing in full.
const maxFeedBytes = 4 << 20

// FeedSource polls a site's own published RSS or Atom feed — the one
// source type this task's research found genuinely sanctioned for every
// candidate it looked at ("где есть официальный API/RSS/партнёрский фид —
// использовать его"): a feed exists specifically to be fetched by software,
// so there is no robots.txt/ToS tension the way there is for scraping a
// search-results page. See docs/architecture/watch.md for which named
// sites in the task (krisha.kz, kolesa.kz, kaspi.kz, olx.kz, ticketon.kz)
// turned out NOT to allow automated access at all, feed or otherwise.
type FeedSource struct {
	HTTP *http.Client
}

func (FeedSource) Name() string { return "feed" }

func (f FeedSource) Fetch(ctx context.Context, w Watch) ([]Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml")
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed: %s returned %d", w.URL, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes))
	if err != nil {
		return nil, err
	}
	if items, ok := parseRSS(b); ok {
		return items, nil
	}
	if items, ok := parseAtom(b); ok {
		return items, nil
	}
	return nil, fmt.Errorf("feed: %s is not a recognizable RSS or Atom feed", w.URL)
}

type rssDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	GUID        string `xml:"guid"`
}

func parseRSS(b []byte) ([]Item, bool) {
	var doc rssDoc
	if err := xml.Unmarshal(b, &doc); err != nil || len(doc.Channel.Items) == 0 {
		return nil, false
	}
	items := make([]Item, 0, len(doc.Channel.Items))
	for _, it := range doc.Channel.Items {
		id := it.GUID
		if id == "" {
			id = it.Link
		}
		text := it.Title + " " + it.Description
		price, _ := ParsePrice(text)
		items = append(items, Item{ID: id, Title: strings.TrimSpace(it.Title), Description: strings.TrimSpace(it.Description), URL: it.Link, Price: price})
	}
	return items, true
}

type atomDoc struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string     `xml:"title"`
	ID      string     `xml:"id"`
	Summary string     `xml:"summary"`
	Content string     `xml:"content"`
	Links   []atomLink `xml:"link"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

func (e atomEntry) link() string {
	best := ""
	for _, l := range e.Links {
		if l.Rel == "" || l.Rel == "alternate" {
			return l.Href
		}
		best = l.Href
	}
	return best
}

func parseAtom(b []byte) ([]Item, bool) {
	var doc atomDoc
	if err := xml.Unmarshal(b, &doc); err != nil || len(doc.Entries) == 0 {
		return nil, false
	}
	items := make([]Item, 0, len(doc.Entries))
	for _, e := range doc.Entries {
		desc := e.Summary
		if desc == "" {
			desc = e.Content
		}
		id := e.ID
		if id == "" {
			id = e.link()
		}
		price, _ := ParsePrice(e.Title + " " + desc)
		items = append(items, Item{ID: id, Title: strings.TrimSpace(e.Title), Description: strings.TrimSpace(desc), URL: e.link(), Price: price})
	}
	return items, true
}

// pricePattern matches a number (with optional thousand separators) right
// before a unit word or currency sign — "250 000 ₸", "250 тыс", "8 млн",
// "500000 KZT". It is deliberately best-effort: a feed item that doesn't
// match just has Price == 0 (unknown), which MatchHard always lets through.
var pricePattern = regexp.MustCompile(`(?i)([\d][\d\s.,]*)\s*(тыс\w*|млн\w*|KZT|₸|тенге)?`)

// ParsePrice extracts the first plausible price from free text. ok is
// false when nothing price-shaped was found.
func ParsePrice(text string) (float64, bool) {
	for _, m := range pricePattern.FindAllStringSubmatch(text, -1) {
		raw := strings.NewReplacer(" ", "", " ", "", ",", "").Replace(m[1])
		// A short bare number with no unit ("3-комнатная", a year) is not a
		// price; the same short number with "тыс"/"млн" attached is.
		if len(raw) < 3 && m[2] == "" {
			continue
		}
		raw = strings.TrimRight(raw, ".")
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || n <= 0 {
			continue
		}
		switch strings.ToLower(m[2]) {
		case "тыс", "тысяч", "тысячи":
			n *= 1000
		case "млн", "миллион", "миллиона", "миллионов":
			n *= 1_000_000
		}
		return n, true
	}
	return 0, false
}
