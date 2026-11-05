// Package rates reads official KZT exchange rates from the National Bank of
// Kazakhstan's RSS feed (no API key needed). The feed already carries each
// rate's change versus the previous business day, so one request is enough.
package rates

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	HTTP    *http.Client
	FeedURL string
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}, FeedURL: "https://nationalbank.kz/rss/rates_all.xml"}
}

// Rate is the official rate of one currency, in tenge per one unit.
type Rate struct {
	Code   string  `json:"code"`
	KZT    float64 `json:"kzt"`
	Change float64 `json:"change_kzt"` // versus the previous business day
}

type feed struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Description string `xml:"description"`
			Quant       string `xml:"quant"`
			Change      string `xml:"change"`
		} `xml:"item"`
	} `xml:"channel"`
}

var want = map[string]bool{"USD": true, "EUR": true, "RUB": true}

// Rates returns today's USD, EUR and RUB rates.
func (c *Client) Rates(ctx context.Context) (map[string]Rate, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.FeedURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nationalbank.kz: HTTP %d", resp.StatusCode)
	}
	var f feed
	if err := xml.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("nationalbank.kz: decode: %w", err)
	}

	out := map[string]Rate{}
	for _, it := range f.Channel.Items {
		code := strings.TrimSpace(it.Title)
		if !want[code] {
			continue
		}
		kzt, err := strconv.ParseFloat(it.Description, 64)
		if err != nil {
			continue
		}
		quant, err := strconv.ParseFloat(it.Quant, 64)
		if err != nil || quant == 0 {
			quant = 1
		}
		change, _ := strconv.ParseFloat(it.Change, 64)
		out[code] = Rate{Code: code, KZT: kzt / quant, Change: change / quant}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nationalbank.kz: none of %v found in the feed", []string{"USD", "EUR", "RUB"})
	}
	return out, nil
}
