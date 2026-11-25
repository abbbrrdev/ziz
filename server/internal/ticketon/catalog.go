package ticketon

import (
	"context"
	"fmt"
	"net/url"
)

// Movie is one entry from the cinema catalog listing (GET
// /catalog/v2/events?category=cinema). EventID is what every later
// endpoint wants; Slug is only for building the human-facing event page URL.
type Movie struct {
	EventID  int    `json:"event_id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Age      string `json:"-"` // "16+", from age_category.name
	MinPrice int    `json:"-"` // detail.min_price_with_service_fee
	Venue    string `json:"-"` // detail.venue_name — the single nearest venue the listing bothers to name
}

// Movies lists films in category "cinema", optionally narrowed to one city
// (cityCode is the lowercase slug the site itself uses, e.g. "almaty" —
// confirmed to filter correctly; leave empty for every city combined).
// pageSize caps around 24 on the real site; totalPages tells the caller
// whether to ask for page+1.
func (c *Client) Movies(ctx context.Context, cityCode string, page, pageSize int) (movies []Movie, totalPages int, err error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 24
	}
	q := url.Values{"category": {"cinema"}, "page": {fmt.Sprint(page)}, "page_size": {fmt.Sprint(pageSize)}}
	if cityCode != "" {
		q.Set("city", cityCode)
	}
	var raw struct {
		Data []struct {
			EventID int    `json:"event_id"`
			Name    string `json:"name"`
			Slug    string `json:"slug"`
			AgeCat  struct {
				Name string `json:"name"`
			} `json:"age_category"`
			Detail struct {
				MinPriceWithFee int    `json:"min_price_with_service_fee"`
				VenueName       string `json:"venue_name"`
			} `json:"detail"`
		} `json:"data"`
		Meta struct {
			TotalPages int `json:"total_pages"`
		} `json:"meta"`
	}
	u := c.BaseURL + "/catalog/v2/events?" + q.Encode()
	if err := c.get(ctx, u, &raw); err != nil {
		return nil, 0, err
	}
	movies = make([]Movie, len(raw.Data))
	for i, m := range raw.Data {
		movies[i] = Movie{
			EventID: m.EventID, Name: m.Name, Slug: m.Slug, Age: m.AgeCat.Name,
			MinPrice: m.Detail.MinPriceWithFee, Venue: m.Detail.VenueName,
		}
	}
	return movies, raw.Meta.TotalPages, nil
}

// MovieDetail is GET /catalog/v2/event/{slug} — the one call that resolves
// a slug (what a share link or search result carries) to the numeric
// EventID every other endpoint actually needs.
type MovieDetail struct {
	EventID     int               `json:"event_id"`
	Name        string            `json:"name"`
	Slug        string            `json:"slug"`
	MinAge      int               `json:"-"` // age_category.min_age
	Attributes  map[string]string `json:"-"` // attributes.ru, e.g. "Режиссер" -> name
	Available   bool              `json:"available_for_purchase"`
	HasSessions bool              `json:"has_sessions"`
}

// EventSlug resolves event_id → slug directly (GET /catalog/v1/event/slug/{id}),
// the reverse of MovieDetail. Exists so the authenticated booking flow only
// ever needs to carry event_id around (from ticketon_sessions) instead of
// also threading a slug through every tool call — a slug that would
// otherwise have to come from a second, separately-filtered ticketon_movies
// lookup that can fail even when the event_id itself is perfectly valid
// (seen in practice: the catalog listing for one city didn't carry a movie
// whose sessions in that very city were already fetched successfully).
func (c *Client) EventSlug(ctx context.Context, eventID int) (string, error) {
	var raw struct {
		Slug string `json:"slug"`
	}
	u := fmt.Sprintf("%s/catalog/v1/event/slug/%d", c.BaseURL, eventID)
	if err := c.get(ctx, u, &raw); err != nil {
		return "", err
	}
	return raw.Slug, nil
}

func (c *Client) MovieDetail(ctx context.Context, slug string) (MovieDetail, error) {
	var raw struct {
		EventID int    `json:"event_id"`
		Name    string `json:"name"`
		Slug    string `json:"slug"`
		AgeCat  struct {
			MinAge int `json:"min_age"`
		} `json:"age_category"`
		Attributes map[string]map[string]string `json:"attributes"`
		Available  bool                         `json:"available_for_purchase"`
		Has        bool                         `json:"has_sessions"`
	}
	u := c.BaseURL + "/catalog/v2/event/" + url.PathEscape(slug)
	if err := c.get(ctx, u, &raw); err != nil {
		return MovieDetail{}, err
	}
	return MovieDetail{
		EventID: raw.EventID, Name: raw.Name, Slug: raw.Slug, MinAge: raw.AgeCat.MinAge,
		Attributes: raw.Attributes["ru"], Available: raw.Available, HasSessions: raw.Has,
	}, nil
}
