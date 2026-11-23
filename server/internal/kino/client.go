// Package kino talks to kino.kz's own tRPC API (the one its website uses).
// Reading movies and sessions needs no login; the city is chosen by the
// "city" cookie (1 = Астана, 2 = Алматы).
package kino

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	CityAstana = 1
	CityAlmaty = 2
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func New() *Client {
	return &Client{BaseURL: "https://kino.kz", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

type Movie struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	Original string   `json:"original,omitempty"`
	Age      int      `json:"age"`
	Minutes  int      `json:"minutes,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	Premiere string   `json:"premiere,omitempty"`
	PreSale  bool     `json:"pre_sale,omitempty"`
	Top      bool     `json:"top,omitempty"`
}

type Session struct {
	Time    string `json:"time"` // "18:50"
	Cinema  string `json:"cinema"`
	Address string `json:"address,omitempty"`
	Hall    string `json:"hall"`
	Format  string `json:"format,omitempty"` // IMAX, 3D …
	Lang    string `json:"lang,omitempty"`
	Adult   int    `json:"adult_kzt,omitempty"`
	Student int    `json:"student_kzt,omitempty"`
	Child   int    `json:"child_kzt,omitempty"`
	VIP     int    `json:"vip_kzt,omitempty"`
	BuyURL  string `json:"buy_url"`
	// SessionID and CinemaID are the same ids already encoded in BuyURL —
	// exposed as plain fields too so a tool can pass them to Booking's
	// HallPlan/Reserve without parsing them back out of a URL.
	SessionID int `json:"session_id"`
	CinemaID  int `json:"cinema_id"`
}

// Movies lists films showing in the city between from and to (inclusive dates).
func (c *Client) Movies(ctx context.Context, city int, from, to time.Time) ([]Movie, error) {
	in := map[string]any{
		"startDate": from.Format(time.DateOnly), "endDate": to.Format(time.DateOnly),
		"lang": nil, "movieGenreIds": nil, "ageRestriction": nil, "cinemaId": nil,
		"sortBy": nil, "sortOrder": nil, "moodType": nil,
	}
	var raw []struct {
		ID           int    `json:"id"`
		Name         string `json:"name"`
		NameOrigin   string `json:"name_origin"`
		Age          int    `json:"age_restriction"`
		Duration     int    `json:"duration"`
		PremiereKaz  string `json:"premiere_kaz"`
		IsPreSales   bool   `json:"is_pre_sales"`
		IsTop        bool   `json:"is_top"`
		GenresDetail []struct {
			Title string `json:"title"`
		} `json:"genres"`
	}
	if err := c.call(ctx, "sessions.findMovies", city, in, &raw); err != nil {
		return nil, err
	}
	out := make([]Movie, 0, len(raw))
	for _, m := range raw {
		mv := Movie{ID: m.ID, Name: m.Name, Age: m.Age, Minutes: m.Duration, PreSale: m.IsPreSales, Top: m.IsTop}
		if m.NameOrigin != "" && m.NameOrigin != m.Name {
			mv.Original = m.NameOrigin
		}
		if len(m.PremiereKaz) >= 10 {
			mv.Premiere = m.PremiereKaz[:10]
		}
		for _, g := range m.GenresDetail {
			mv.Genres = append(mv.Genres, g.Title)
		}
		out = append(out, mv)
	}
	return out, nil
}

// Sessions lists all showtimes of a movie on a date, sorted by time.
func (c *Client) Sessions(ctx context.Context, city, movieID int, date time.Time) ([]Session, error) {
	in := map[string]any{"id": movieID, "date": date.Format(time.DateOnly), "lang": nil}
	var raw struct {
		Sessions []struct {
			Session struct {
				ID        int    `json:"id"`
				SessionID int    `json:"session_id"`
				Adult     int    `json:"adult"`
				Child     int    `json:"child"`
				Student   int    `json:"student"`
				VIP       int    `json:"vip"`
				Hour      string `json:"hour"`
				Minutes   string `json:"minutes"`
				Lang      string `json:"lang_label"`
				Is3D      bool   `json:"is_3_d"`
				IMAX      bool   `json:"is_imax"`
				Atmos     bool   `json:"is_atmos"`
				FDX       bool   `json:"is_fdx"`
				Provider  string `json:"provider_link"`
			} `json:"session"`
			Cinema struct {
				ID      int    `json:"id"`
				Name    string `json:"name"`
				Address string `json:"address"`
			} `json:"cinema"`
			Hall struct {
				Name string `json:"name"`
			} `json:"hall"`
		} `json:"sessions"`
	}
	if err := c.call(ctx, "sessions.getSessions", city, in, &raw); err != nil {
		return nil, err
	}

	out := make([]Session, 0, len(raw.Sessions))
	for _, r := range raw.Sessions {
		s := r.Session
		var formats []string
		for _, f := range []struct {
			on   bool
			name string
		}{{s.IMAX, "IMAX"}, {s.Is3D, "3D"}, {s.Atmos, "Atmos"}, {s.FDX, "4DX"}} {
			if f.on {
				formats = append(formats, f.name)
			}
		}
		lang := s.Lang
		if lang == "-" {
			lang = ""
		}
		out = append(out, Session{
			Time:      fmt.Sprintf("%s:%s", pad2(s.Hour), pad2(s.Minutes)),
			Cinema:    r.Cinema.Name,
			Address:   r.Cinema.Address,
			Hall:      r.Hall.Name,
			Format:    strings.Join(formats, " "),
			Lang:      lang,
			Adult:     s.Adult,
			Student:   s.Student,
			Child:     s.Child,
			VIP:       s.VIP,
			BuyURL:    c.buyURL(movieID, s.SessionID, r.Cinema.ID, city, s.Provider),
			SessionID: s.SessionID,
			CinemaID:  r.Cinema.ID,
		})
	}
	slices.SortStableFunc(out, func(a, b Session) int { return cmp.Compare(a.Time, b.Time) })
	return out, nil
}

// Event is a concert, play, standup show, match, tour, exhibition, etc. —
// anything kino.kz sells besides movies.
type Event struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`      // Russian, e.g. "Концерт"
	CategorySlug string `json:"category_slug"` // for EventSessions' buy_url, e.g. "concert"
	Venue        string `json:"venue,omitempty"`
	City         string `json:"city,omitempty"`
	Age          int    `json:"age"`
	PriceFromKZT int    `json:"price_from_kzt,omitempty"`
	NextDate     string `json:"next_date,omitempty"` // YYYY-MM-DD, soonest known session
	PreSale      bool   `json:"pre_sale,omitempty"`
}

// EventSession is one showtime of an Event: date/time, price "from" and the
// link to buy tickets.
type EventSession struct {
	Date      string `json:"date"` // YYYY-MM-DD
	Time      string `json:"time"` // "19:00"
	Lang      string `json:"lang,omitempty"`
	PriceFrom int    `json:"price_from_kzt"`
	Seats     int    `json:"available_seats,omitempty"`
	BuyURL    string `json:"buy_url"`
}

// Events lists events of one category showing in the city between from and
// to (inclusive dates). category is kino.kz's event_type_id (see Categories).
//
// The API's own per-event "event_type_name" is actually a venue sub-brand
// (e.g. "Punch Club" for a standup club), not the category — so Category
// and CategorySlug come from the category we asked for, not from the response.
func (c *Client) Events(ctx context.Context, city, category int, from, to time.Time) ([]Event, error) {
	cat, _ := CategoryByID(category)
	in := map[string]any{
		"startDate": from.Format(time.DateOnly), "endDate": to.Format(time.DateOnly),
		"eventTypeId": category, "lang": nil,
	}
	var raw []struct {
		ID              int    `json:"id"`
		Name            string `json:"name"`
		PartnerName     string `json:"partner_name"`
		PartnerCityName string `json:"partner_city_name"`
		AgeRestriction  int    `json:"age_restriction"`
		PriceFrom       int    `json:"price_from"`
		NextSessionDate string `json:"next_session_date"`
		IsPresale       bool   `json:"is_presale"`
	}
	if err := c.call(ctx, "events.findEvents", city, in, &raw); err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(raw))
	for _, e := range raw {
		ev := Event{
			ID: e.ID, Name: e.Name, Category: cat.Name, CategorySlug: cat.Slug, Venue: e.PartnerName,
			City: e.PartnerCityName, Age: e.AgeRestriction, PriceFromKZT: e.PriceFrom, PreSale: e.IsPresale,
		}
		if len(e.NextSessionDate) >= 10 {
			ev.NextDate = e.NextSessionDate[:10]
		}
		out = append(out, ev)
	}
	slices.SortStableFunc(out, func(a, b Event) int { return cmp.Compare(a.NextDate, b.NextDate) })
	return out, nil
}

// EventSessions lists an event's showtimes, soonest first. categorySlug
// comes from the Event (Events' result) and is only used to build buy_url.
func (c *Client) EventSessions(ctx context.Context, city, eventID int, categorySlug string) ([]EventSession, error) {
	in := map[string]any{"id": eventID}
	var raw []struct {
		EventDate           string `json:"event_date"`
		EventTime           string `json:"event_time"`
		LangName            string `json:"lang_name"`
		PriceFrom           int    `json:"price_from"`
		SessionID           int    `json:"session_id"`
		AvailableSeatsCount int    `json:"available_seats_count"`
	}
	if err := c.call(ctx, "events.getSessions", city, in, &raw); err != nil {
		return nil, err
	}
	out := make([]EventSession, 0, len(raw))
	for _, s := range raw {
		lang := s.LangName
		if lang == "-" {
			lang = ""
		}
		out = append(out, EventSession{
			Date: s.EventDate, Time: s.EventTime, Lang: lang,
			PriceFrom: s.PriceFrom, Seats: s.AvailableSeatsCount,
			BuyURL: c.eventBuyURL(categorySlug, eventID, s.SessionID),
		})
	}
	slices.SortStableFunc(out, func(a, b EventSession) int { return cmp.Compare(a.Date+a.Time, b.Date+b.Time) })
	return out, nil
}

// eventBuyURL is the seat-selection page of an event session.
func (c *Client) eventBuyURL(categorySlug string, eventID, sessionID int) string {
	return fmt.Sprintf("%s/ru/event/%s/%d/tickets/%d", c.BaseURL, categorySlug, eventID, sessionID)
}

// FindEvent returns events whose name contains the query (case-insensitive).
func FindEvent(events []Event, query string) []Event {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return events
	}
	var out []Event
	for _, e := range events {
		if strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}

// buyURL is the seat-selection page of a session: the user taps it,
// picks seats and pays inside kino.kz with their saved card / Apple Pay.
func (c *Client) buyURL(movieID, sessionID, cinemaID, city int, provider string) string {
	if provider != "" {
		return provider
	}
	return fmt.Sprintf("%s/ru/movie/%d/tickets/%d?cinemaId=%d&cityId=%d", c.BaseURL, movieID, sessionID, cinemaID, city)
}

// call performs a single-procedure tRPC batch GET and decodes result.data.json.
func (c *Client) call(ctx context.Context, proc string, city int, input map[string]any, out any) error {
	meta := map[string][]string{}
	for k, v := range input {
		if v == nil {
			meta[k] = []string{"undefined"}
		}
	}
	payload := map[string]any{"0": map[string]any{"json": input, "meta": map[string]any{"values": meta, "v": 1}}}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/api/trpc/%s?batch=1&input=%s", c.BaseURL, proc, url.QueryEscape(string(b)))

	var lastErr error
	for attempt := range 3 { // kino.kz occasionally answers 503
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 700 * time.Millisecond):
			}
		}
		lastErr = c.do(ctx, u, city, out)
		var se statusErr
		if lastErr == nil || !(errors.As(lastErr, &se) && se >= 500) {
			return lastErr
		}
	}
	return lastErr
}

type statusErr int

func (e statusErr) Error() string { return fmt.Sprintf("kino.kz: HTTP %d", int(e)) }

func (c *Client) do(ctx context.Context, u string, city int, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Ziz/0.1")
	req.AddCookie(&http.Cookie{Name: "city", Value: fmt.Sprint(city)})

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

	var batch []struct {
		Result *struct {
			Data struct {
				JSON json.RawMessage `json:"json"`
			} `json:"data"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &batch); err != nil {
		return fmt.Errorf("kino.kz: decode: %w", err)
	}
	if len(batch) == 0 || batch[0].Result == nil {
		msg := "empty response"
		if len(batch) > 0 && len(batch[0].Error) > 0 {
			msg = string(batch[0].Error)
		}
		return fmt.Errorf("kino.kz: %s", truncate(msg, 300))
	}
	return json.Unmarshal(batch[0].Result.Data.JSON, out)
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// FilterSessions keeps sessions starting at or after `after` (HH:MM, may be empty)
// and, if cinema is non-empty, only those whose cinema name contains it.
func FilterSessions(in []Session, after, cinema string) []Session {
	cinema = strings.ToLower(strings.TrimSpace(cinema))
	if after = strings.TrimSpace(after); len(after) == 4 && after[1] == ':' {
		after = "0" + after
	}
	return slices.DeleteFunc(slices.Clone(in), func(s Session) bool {
		if after != "" && s.Time < after {
			return true
		}
		return cinema != "" && !strings.Contains(strings.ToLower(s.Cinema), cinema)
	})
}

// FindMovie returns movies whose title contains the query (case-insensitive).
func FindMovie(movies []Movie, query string) []Movie {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []Movie
	for _, m := range movies {
		if strings.Contains(strings.ToLower(m.Name), q) || strings.Contains(strings.ToLower(m.Original), q) {
			out = append(out, m)
		}
	}
	return out
}
