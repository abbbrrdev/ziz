package ticketon

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

// Session is one showtime from GET /event/v1/events/{id}/sessions/movie.
// MinPrice arrives as a JSON string on this endpoint (unlike SessionInfo's
// tariffs, which use numbers) — kept as a string here too rather than
// parsing it, since nothing here needs to do arithmetic on it.
type Session struct {
	ID       int    `json:"id"`
	Time     string `json:"time"` // RFC3339, e.g. "2026-11-24T22:00:00+05:00"
	Format   string `json:"format"`
	Language string `json:"language"`
	MinPrice string `json:"min_price_with_service_fee"`
	Status   string `json:"sales_status"` // "on_sale", …
	HallID   int    `json:"hall_id"`
	HallName string `json:"hall_name"`
	VenueID  int    `json:"venue_id"`
	Venue    string `json:"venue_name"`
	Address  string `json:"address"`
	CityID   int    `json:"-"`
}

// Sessions lists a movie's showtimes on one day in one city. date_day is
// the calendar date the person asked about; cityID is CityAlmaty/CityAstana
// (see their doc comment — no broader city directory confirmed yet).
func (c *Client) Sessions(ctx context.Context, eventID int, date time.Time, cityID int) ([]Session, error) {
	q := url.Values{
		"id":       {fmt.Sprint(eventID)},
		"date_day": {date.Format(time.DateOnly)},
		"city_id":  {fmt.Sprint(cityID)},
	}
	var raw struct {
		Sessions []struct {
			ID       int    `json:"id"`
			Time     string `json:"time"`
			Format   string `json:"format"`
			Language string `json:"language"`
			MinPrice string `json:"min_price_with_service_fee"`
			Status   string `json:"sales_status"`
			HallID   int    `json:"hall_id"`
			HallName string `json:"hall_name"`
			VenueID  int    `json:"venue_id"`
			Venue    string `json:"venue_name"`
			Address  string `json:"address"`
			City     struct {
				ID int `json:"id"`
			} `json:"city"`
		} `json:"sessions"`
	}
	u := fmt.Sprintf("%s/event/v1/events/%d/sessions/movie?%s", c.BaseURL, eventID, q.Encode())
	if err := c.get(ctx, u, &raw); err != nil {
		return nil, err
	}
	out := make([]Session, len(raw.Sessions))
	for i, s := range raw.Sessions {
		out[i] = Session{
			ID: s.ID, Time: s.Time, Format: s.Format, Language: s.Language, MinPrice: s.MinPrice,
			Status: s.Status, HallID: s.HallID, HallName: s.HallName, VenueID: s.VenueID,
			Venue: s.Venue, Address: s.Address, CityID: s.City.ID,
		}
	}
	return out, nil
}
