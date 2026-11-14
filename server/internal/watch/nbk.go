package watch

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const (
	// SourceNBKRates is the fixed, official National Bank of Kazakhstan rate
	// feed. Unlike a person-supplied site, it needs no URL parameter.
	SourceNBKRates = "nbk_rates"
	NBKRatesURL    = "https://nationalbank.kz/rss/rates_all.xml"
)

// NBKRateSource reads one official currency rate from the National Bank's
// published RSS feed. FeedURL is injectable only for tests.
type NBKRateSource struct {
	HTTP    *http.Client
	FeedURL string
}

func (NBKRateSource) Name() string { return SourceNBKRates }

func (s NBKRateSource) Fetch(ctx context.Context, w Watch) ([]Item, error) {
	currency := strings.ToUpper(strings.TrimSpace(w.Currency))
	if len(currency) != 3 {
		return nil, fmt.Errorf("nbk rates: bad currency %q", w.Currency)
	}
	feedURL := s.FeedURL
	if feedURL == "" {
		feedURL = NBKRatesURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nbk rates: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes))
	if err != nil {
		return nil, err
	}
	var feed struct {
		Channel struct {
			Items []struct {
				Code  string `xml:"title"`
				Rate  string `xml:"description"`
				Quant string `xml:"quant"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("nbk rates: decode: %w", err)
	}
	for _, entry := range feed.Channel.Items {
		if strings.EqualFold(strings.TrimSpace(entry.Code), currency) {
			rate, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(entry.Rate), ",", "."), 64)
			if err != nil {
				return nil, fmt.Errorf("nbk rates: %s rate: %w", currency, err)
			}
			quant, err := strconv.ParseFloat(strings.TrimSpace(entry.Quant), 64)
			if err != nil || quant == 0 {
				quant = 1
			}
			rate /= quant
			return []Item{{
				ID:          "nbk-" + currency,
				Title:       "Курс " + currency + " Нацбанка РК",
				Description: fmt.Sprintf("Официальный курс: %.2f ₸ за 1 %s", rate, currency),
				Price:       rate,
				URL:         NBKRatesURL,
			}}, nil
		}
	}
	return nil, fmt.Errorf("nbk rates: currency %s not found", currency)
}
