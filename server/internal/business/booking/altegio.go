package booking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUnsupported = errors.New("booking: Altegio operation requires verified identity integration")

// Altegio connects one company/location to Altegio. Credentials must come
// from configuration and that company's encrypted profile respectively.
type Altegio struct {
	base, location, partner, user string
	http                          *http.Client
	timezone                      *time.Location
}

func NewAltegio(base, location, partner, user string, client *http.Client, tz *time.Location) (*Altegio, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, ErrInvalid
	}
	if n, e := strconv.ParseUint(location, 10, 64); e != nil || n == 0 || partner == "" || user == "" || strings.ContainsAny(partner+user, "\r\n") || tz == nil {
		return nil, ErrInvalid
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Altegio{base: strings.TrimRight(base, "/"), location: location, partner: partner, user: user, http: client, timezone: tz}, nil
}
func (a *Altegio) get(ctx context.Context, path string, q url.Values, out any) error {
	u := a.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.partner)
	req.Header.Set("Accept", "application/vnd.api.v2+json")
	req.Header.Set("Content-Type", "application/json")
	// Do not follow redirects: Authorization must never leave the configured host.
	client := *a.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("booking: Altegio request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("booking: Altegio HTTP %d", resp.StatusCode)
	}
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	if err = dec.Decode(&envelope); err != nil || !envelope.Success {
		return errors.New("booking: invalid Altegio response")
	}
	if err = json.Unmarshal(envelope.Data, out); err != nil {
		return errors.New("booking: invalid Altegio data")
	}
	return nil
}
func (a *Altegio) Services(ctx context.Context) ([]Service, error) {
	var data struct {
		Services []struct {
			ID       int64   `json:"id"`
			Title    string  `json:"title"`
			PriceMin float64 `json:"price_min"`
			PriceMax float64 `json:"price_max"`
			Length   int64   `json:"session_length"`
		} `json:"services"`
	}
	if err := a.get(ctx, "/book_services/"+a.location, url.Values{"without_seances": {"1"}}, &data); err != nil {
		return nil, err
	}
	out := make([]Service, 0, len(data.Services))
	for _, s := range data.Services { // Prices can be ranges and duration depends on staff; don't invent either.
		price := int64(0)
		if s.PriceMin == s.PriceMax && s.PriceMin >= 0 {
			price = int64(s.PriceMin * 100)
		}
		out = append(out, Service{ID: strconv.FormatInt(s.ID, 10), Name: s.Title, PriceMinor: price, Duration: time.Duration(s.Length) * time.Second})
	}
	return out, nil
}
func (a *Altegio) Staff(ctx context.Context) ([]Staff, error) {
	var data []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := a.get(ctx, "/book_staff/"+a.location, nil, &data); err != nil {
		return nil, err
	}
	out := make([]Staff, 0, len(data))
	for _, s := range data {
		out = append(out, Staff{ID: strconv.FormatInt(s.ID, 10), Name: s.Name})
	}
	return out, nil
}
func (a *Altegio) Slots(ctx context.Context, service, staff string, from, to time.Time) ([]Slot, error) {
	if _, err := strconv.ParseUint(service, 10, 64); err != nil {
		return nil, ErrInvalid
	}
	if _, err := strconv.ParseUint(staff, 10, 64); err != nil {
		return nil, ErrInvalid
	}
	if !from.Before(to) || to.Sub(from) > 31*24*time.Hour {
		return nil, ErrInvalid
	}
	start := from.In(a.timezone)
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, a.timezone)
	var out []Slot
	for day.Before(to) {
		var data []struct {
			DateTime time.Time `json:"datetime"`
		}
		path := "/book_times/" + a.location + "/" + staff + "/" + day.Format("2006-01-02")
		if err := a.get(ctx, path, url.Values{"service_ids[]": {service}}, &data); err != nil {
			return nil, err
		}
		for _, v := range data {
			if !v.DateTime.Before(from) && v.DateTime.Before(to) {
				out = append(out, Slot{ServiceID: service, StaffID: staff, Start: v.DateTime})
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return out, nil
}

// TODO: Integrate the provider's phone-verification/identity flow and its
// per-location booking form settings before enabling mutations or lookups.
// Arbitrary phone text and Telegram IDs cannot establish ownership in Altegio;
// the public booking API may additionally demand an SMS code and full name.
func (a *Altegio) Book(context.Context, Slot, Client) (Appointment, error) {
	return Appointment{}, ErrUnsupported
}
func (a *Altegio) Reschedule(context.Context, string, Client, Slot) (Appointment, error) {
	return Appointment{}, ErrUnsupported
}
func (a *Altegio) Cancel(context.Context, string, Client) error { return ErrUnsupported }
func (a *Altegio) FindClientBookings(context.Context, Client) ([]Appointment, error) {
	return nil, ErrUnsupported
}

var _ BookingProvider = (*Altegio)(nil)
