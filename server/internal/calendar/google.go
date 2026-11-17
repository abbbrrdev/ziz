package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// GoogleClient talks to the Google Calendar API v3 (events + freeBusy) on
// the person's primary calendar. All calls take a bearer access token —
// internal/google.Service provides and refreshes it.
type GoogleClient struct {
	HTTP    *http.Client
	BaseURL string // https://www.googleapis.com/calendar/v3
}

func NewGoogleClient() *GoogleClient {
	return &GoogleClient{HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: "https://www.googleapis.com/calendar/v3"}
}

type gEventTime struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

type gEvent struct {
	ID          string      `json:"id,omitempty"`
	Summary     string      `json:"summary"`
	Location    string      `json:"location,omitempty"`
	Description string      `json:"description,omitempty"`
	Start       *gEventTime `json:"start,omitempty"`
	End         *gEventTime `json:"end,omitempty"`
}

func toGEvent(e Event) gEvent {
	tz := e.Start.Location().String()
	return gEvent{
		ID: e.ID, Summary: e.Title, Location: e.Location, Description: e.Notes,
		Start: &gEventTime{DateTime: e.Start.Format(time.RFC3339), TimeZone: tz},
		End:   &gEventTime{DateTime: e.End.Format(time.RFC3339), TimeZone: tz},
	}
}

func fromGEvent(g gEvent, loc *time.Location) (Event, error) {
	start, err := parseGTime(g.Start, loc)
	if err != nil {
		return Event{}, fmt.Errorf("start: %w", err)
	}
	end, err := parseGTime(g.End, loc)
	if err != nil {
		return Event{}, fmt.Errorf("end: %w", err)
	}
	return Event{ID: g.ID, Title: g.Summary, Location: g.Location, Notes: g.Description, Start: start, End: end}, nil
}

func parseGTime(t *gEventTime, loc *time.Location) (time.Time, error) {
	if t == nil || t.DateTime == "" {
		return time.Time{}, nil // all-day events (date only) aren't used by Ziz's bookings
	}
	parsed, err := time.Parse(time.RFC3339, t.DateTime)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.In(loc), nil
}

// List returns events on the primary calendar overlapping [from, to).
func (c *GoogleClient) List(ctx context.Context, token string, from, to time.Time, loc *time.Location) ([]Event, error) {
	q := url.Values{
		"timeMin": {from.Format(time.RFC3339)}, "timeMax": {to.Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"},
	}
	var raw struct {
		Items []gEvent `json:"items"`
	}
	if err := c.get(ctx, token, c.BaseURL+"/calendars/primary/events?"+q.Encode(), &raw); err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(raw.Items))
	for _, g := range raw.Items {
		e, err := fromGEvent(g, loc)
		if err != nil {
			continue // skip events we can't parse (e.g. all-day) rather than fail the whole list
		}
		out = append(out, e)
	}
	return out, nil
}

// ListBirthdays fetches the all-day birthday events Google exposes on the
// connected calendar. It intentionally requests only eventType=birthday and
// maps each result to a name and MM-DD — no contact ids or descriptions are
// retained by Ziz.
func (c *GoogleClient) ListBirthdays(ctx context.Context, token string, now time.Time, loc *time.Location) ([]Birthday, error) {
	from := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	to := from.AddDate(1, 0, 1)
	q := url.Values{
		"timeMin":      {from.Format(time.RFC3339)},
		"timeMax":      {to.Format(time.RFC3339)},
		"singleEvents": {"true"},
		"orderBy":      {"startTime"},
		"eventTypes":   {"birthday"},
	}
	var raw struct {
		Items []struct {
			Summary   string     `json:"summary"`
			EventType string     `json:"eventType"`
			Start     gEventTime `json:"start"`
		} `json:"items"`
	}
	if err := c.get(ctx, token, c.BaseURL+"/calendars/primary/events?"+q.Encode(), &raw); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []Birthday
	for _, event := range raw.Items {
		if event.EventType != "" && event.EventType != "birthday" {
			continue
		}
		date, err := time.Parse(time.DateOnly, event.Start.Date)
		if err != nil {
			continue
		}
		name := birthdayName(event.Summary)
		if name == "" {
			continue
		}
		birthday := date.Format("01-02")
		key := strings.ToLower(name) + "\x00" + birthday
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Birthday{Name: name, Birthday: birthday})
	}
	return out, nil
}

// FreeBusy queries busy ranges on the primary calendar in [from, to).
func (c *GoogleClient) FreeBusy(ctx context.Context, token string, from, to time.Time, loc *time.Location) ([]Range, error) {
	body, _ := json.Marshal(map[string]any{
		"timeMin": from.Format(time.RFC3339), "timeMax": to.Format(time.RFC3339),
		"items": []map[string]string{{"id": "primary"}},
	})
	var raw struct {
		Calendars struct {
			Primary struct {
				Busy []struct{ Start, End string } `json:"busy"`
			} `json:"primary"`
		} `json:"calendars"`
	}
	if err := c.do(ctx, token, http.MethodPost, c.BaseURL+"/freeBusy", body, &raw); err != nil {
		return nil, err
	}
	out := make([]Range, 0, len(raw.Calendars.Primary.Busy))
	for _, b := range raw.Calendars.Primary.Busy {
		start, err := time.Parse(time.RFC3339, b.Start)
		if err != nil {
			continue
		}
		end, err := time.Parse(time.RFC3339, b.End)
		if err != nil {
			continue
		}
		out = append(out, Range{Start: start.In(loc), End: end.In(loc)})
	}
	return out, nil
}

// Get fetches a single event by id.
func (c *GoogleClient) Get(ctx context.Context, token, id string, loc *time.Location) (Event, error) {
	var g gEvent
	if err := c.get(ctx, token, c.BaseURL+"/calendars/primary/events/"+id, &g); err != nil {
		return Event{}, err
	}
	return fromGEvent(g, loc)
}

// Create inserts a new event on the primary calendar.
func (c *GoogleClient) Create(ctx context.Context, token string, e Event) (Event, error) {
	body, _ := json.Marshal(toGEvent(e))
	var g gEvent
	if err := c.do(ctx, token, http.MethodPost, c.BaseURL+"/calendars/primary/events", body, &g); err != nil {
		return Event{}, err
	}
	return fromGEvent(g, e.Start.Location())
}

// Update patches an existing event by id.
func (c *GoogleClient) Update(ctx context.Context, token string, e Event) (Event, error) {
	body, _ := json.Marshal(toGEvent(e))
	var g gEvent
	if err := c.do(ctx, token, http.MethodPatch, c.BaseURL+"/calendars/primary/events/"+e.ID, body, &g); err != nil {
		return Event{}, err
	}
	return fromGEvent(g, e.Start.Location())
}

// Delete removes an event by id.
func (c *GoogleClient) Delete(ctx context.Context, token, id string) error {
	return c.do(ctx, token, http.MethodDelete, c.BaseURL+"/calendars/primary/events/"+id, nil, nil)
}

func (c *GoogleClient) get(ctx context.Context, token, u string, out any) error {
	return c.do(ctx, token, http.MethodGet, u, nil, out)
}

func (c *GoogleClient) do(ctx context.Context, token, method, u string, body []byte, out any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return redact.Secret(err, token)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return redact.Secret(err, token)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("calendar %s %s: status %d: %s", method, u, resp.StatusCode, trimBody(respBody))
	}
	if out == nil || len(respBody) == 0 {
		return nil
	}
	return json.Unmarshal(respBody, out)
}

func trimBody(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}

// googleProvider adapts GoogleClient to Provider for one handle, resolving a
// fresh access token (and this person's time zone) on every call.
type googleProvider struct {
	client  *GoogleClient
	tokenFn func(context.Context) (string, error)
	loc     *time.Location
}

func (p googleProvider) token(ctx context.Context) (string, error) { return p.tokenFn(ctx) }

func (p googleProvider) List(ctx context.Context, from, to time.Time) ([]Event, error) {
	token, err := p.token(ctx)
	if err != nil {
		return nil, err
	}
	return p.client.List(ctx, token, from, to, p.loc)
}

func (p googleProvider) Get(ctx context.Context, id string) (Event, error) {
	token, err := p.token(ctx)
	if err != nil {
		return Event{}, err
	}
	return p.client.Get(ctx, token, id, p.loc)
}

func (p googleProvider) FreeBusy(ctx context.Context, from, to time.Time) ([]Range, error) {
	token, err := p.token(ctx)
	if err != nil {
		return nil, err
	}
	return p.client.FreeBusy(ctx, token, from, to, p.loc)
}

func (p googleProvider) Create(ctx context.Context, e Event) (Event, error) {
	token, err := p.token(ctx)
	if err != nil {
		return Event{}, err
	}
	return p.client.Create(ctx, token, e)
}

func (p googleProvider) Update(ctx context.Context, e Event) (Event, error) {
	token, err := p.token(ctx)
	if err != nil {
		return Event{}, err
	}
	return p.client.Update(ctx, token, e)
}

func (p googleProvider) Delete(ctx context.Context, id string) error {
	token, err := p.token(ctx)
	if err != nil {
		return err
	}
	return p.client.Delete(ctx, token, id)
}
