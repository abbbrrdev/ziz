// Package ticketon talks to Ticketon.kz's own REST API — the one its
// website (ticketon.kz, a TanStack Start SPA under the "Freedom Афиша"
// brand) itself calls, through api-gw.ticketon.kz. There is no public API
// documentation; every shape here was reverse-engineered on 2026-11-24 by
// watching the site's real network requests (see docs/architecture/ticketon.md
// for the full capture). Reading the catalog, sessions and hall plan needs
// no login — picking a seat and paying does (phone number + SMS code),
// which this package does not implement yet: that part still needs its own
// capture of the real login/reserve/payment requests.
package ticketon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// City ids used by event/v1's session endpoints — confirmed only for these
// two from a real request; unlike kino.kz there is no known city directory
// endpoint yet to build a fuller lookup from.
const (
	CityAstana = 1
	CityAlmaty = 2
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func New() *Client {
	return &Client{BaseURL: "https://api-gw.ticketon.kz", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

type statusErr int

func (e statusErr) Error() string { return fmt.Sprintf("ticketon.kz: HTTP %d", int(e)) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// get performs an anonymous GET and decodes the JSON body into out. The
// handful of headers below are copied verbatim from a real browser request;
// which of them the API actually requires (as opposed to Cloudflare just
// being used to seeing them) is unconfirmed.
func (c *Client) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "ru")
	req.Header.Set("X-Country-Code", "KAZ")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Ziz/0.1")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return statusErr(resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("ticketon.kz: decode: %w", err)
	}
	return nil
}
