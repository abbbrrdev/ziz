// Package twogis finds places (restaurants, barbers, car washes…) through
// the 2GIS Catalog API: name, address, rating, opening hours and — most
// important for Ziz — the phone and WhatsApp to book through.
// A key is issued at https://platform.2gis.ru (a free demo key works for tests).
package twogis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/redact"
)

type Client struct {
	Key     string
	BaseURL string
	HTTP    *http.Client
}

func New(key string) *Client {
	return &Client{Key: key, BaseURL: "https://catalog.api.2gis.com/3.0/items", HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Source implements places.Finder.
func (c *Client) Source() string { return "2GIS" }

var ErrNoKey = errors.New("2GIS не настроен: нужен ZIZ_2GIS_KEY")

// Search looks for query around (lat, lon) within radius metres.
func (c *Client) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]places.Place, error) {
	if c == nil || c.Key == "" {
		return nil, ErrNoKey
	}
	q := url.Values{}
	q.Set("q", query)
	q.Set("key", c.Key)
	q.Set("type", "branch")
	q.Set("page_size", fmt.Sprint(min(max(limit, 1), 10)))
	if lat != 0 || lon != 0 {
		q.Set("location", fmt.Sprintf("%g,%g", lon, lat))
		q.Set("radius", fmt.Sprint(min(max(radius, 500), 40000)))
	}
	q.Set("fields", "items.point,items.address,items.contact_groups,items.reviews,items.schedule")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, redact.Secret(err, c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, redact.Secret(err, c.Key)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var raw response
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("2gis: decode: %w", err)
	}
	switch raw.Meta.Code {
	case 200:
	case 404:
		return nil, nil // nothing found
	default:
		return nil, fmt.Errorf("2gis: %d %s", raw.Meta.Code, raw.Meta.Error.Message)
	}
	out := make([]places.Place, 0, len(raw.Result.Items))
	for _, it := range raw.Result.Items {
		out = append(out, it.place(now))
	}
	return out, nil
}

// ---- wire format ----

type response struct {
	Meta struct {
		Code  int `json:"code"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"meta"`
	Result struct {
		Items []item `json:"items"`
	} `json:"result"`
}

type item struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AddressName string `json:"address_name"`
	FullAddress string `json:"full_address_name"`
	Point       *struct {
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	} `json:"point"`
	Reviews *struct {
		Rating any `json:"general_rating"` // number or string depending on the key's tier
		Count  int `json:"general_review_count"`
	} `json:"reviews"`
	ContactGroups []struct {
		Contacts []struct {
			Type  string `json:"type"`
			Value string `json:"value"`
			Text  string `json:"text"`
		} `json:"contacts"`
	} `json:"contact_groups"`
	Schedule map[string]json.RawMessage `json:"schedule"`
}

func (it item) place(now time.Time) places.Place {
	p := places.Place{ID: it.ID, Name: it.Name, Address: it.AddressName}
	if p.Address == "" {
		p.Address = it.FullAddress
	}
	if it.Point != nil {
		p.Lat, p.Lon = it.Point.Lat, it.Point.Lon
	}
	if it.Reviews != nil {
		p.Reviews = it.Reviews.Count
		switch v := it.Reviews.Rating.(type) {
		case float64:
			p.Rating = v
		case string:
			fmt.Sscan(v, &p.Rating)
		}
	}
	for _, g := range it.ContactGroups {
		for _, ct := range g.Contacts {
			switch ct.Type {
			case "phone":
				if ph := places.Phone(ct.Value); ph != "" {
					p.Phones = append(p.Phones, ph)
				}
			case "whatsapp":
				if p.WhatsApp == "" {
					p.WhatsApp = places.Phone(ct.Value)
				}
			case "website":
				if p.Website == "" {
					p.Website = ct.Text
				}
			}
		}
	}
	p.Hours = todayHours(it.Schedule, now)
	id, _, _ := strings.Cut(it.ID, "_")
	p.URL = "https://2gis.kz/firm/" + id
	return p
}

func todayHours(s map[string]json.RawMessage, now time.Time) string {
	if len(s) == 0 {
		return ""
	}
	if _, ok := s["is_24x7"]; ok {
		var v bool
		if json.Unmarshal(s["is_24x7"], &v) == nil && v {
			return "круглосуточно"
		}
	}
	day := now.Weekday().String()[:3] // Mon, Tue…
	raw, ok := s[day]
	if !ok {
		return "сегодня выходной"
	}
	var d struct {
		WorkingHours []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"working_hours"`
	}
	if json.Unmarshal(raw, &d) != nil || len(d.WorkingHours) == 0 {
		return ""
	}
	var parts []string
	for _, h := range d.WorkingHours {
		parts = append(parts, h.From+"–"+h.To)
	}
	return strings.Join(parts, ", ")
}
