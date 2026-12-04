// Package places holds what Ziz knows about a place (restaurant, barber, car
// wash…) regardless of where it came from: 2GIS (internal/twogis, needs a key)
// or OpenStreetMap (internal/osm, free).
package places

import (
	"context"
	"fmt"
	"time"
)

type Place struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"` // «ресторан, грузинская кухня»
	Address  string   `json:"address,omitempty"`
	Landmark string   `json:"landmark,omitempty"` // «ТРЦ Хан Шатыр» — the named mall/business centre the place is in or next to
	District string   `json:"district,omitempty"` // «район Есиль» — when nothing closer is known
	Rating   float64  `json:"rating,omitempty"`
	Reviews  int      `json:"reviews,omitempty"`
	Phones   []string `json:"phones,omitempty"`
	WhatsApp string   `json:"whatsapp,omitempty"` // phone in +7… form, if the place lists WhatsApp
	Website  string   `json:"website,omitempty"`
	Hours    string   `json:"hours,omitempty"` // today's hours (2GIS) or the raw opening_hours (OSM)
	Lat      float64  `json:"lat,omitempty"`
	Lon      float64  `json:"lon,omitempty"`
	URL      string   `json:"url,omitempty"` // a card the person can open
}

// MapURL builds a 2GIS link centred on a point — used instead of printing
// raw coordinates when a place has no street address (see
// internal/agent/business.go, internal/shortlink).
func MapURL(lat, lon float64) string {
	return fmt.Sprintf("https://2gis.kz/geo/%g,%g", lon, lat)
}

// Finder searches places around a point (radius in metres).
type Finder interface {
	Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]Place, error)
	Source() string // "2GIS" | "OpenStreetMap"
}

// Phone extracts a +7XXXXXXXXXX number from "+77011234567", "8 701 123 45 67"
// or a wa.me link. Returns "" if it doesn't look like a phone.
func Phone(s string) string {
	var d []byte
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d = append(d, byte(r))
		}
	}
	switch {
	case len(d) == 11 && d[0] == '8':
		d[0] = '7'
	case len(d) == 10:
		d = append([]byte{'7'}, d...)
	}
	if len(d) < 11 || len(d) > 15 {
		return ""
	}
	return "+" + string(d)
}

// Fallback asks Primary (free) first and Secondary (metered) only when
// Primary fails or finds nothing; a Secondary error then doesn't hide
// Primary's answer.
type Fallback struct {
	Primary, Secondary Finder
}

func (f Fallback) Source() string { return f.Primary.Source() }

func (f Fallback) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]Place, error) {
	res, err := f.Primary.Search(ctx, query, lat, lon, radius, limit, now)
	if (err == nil && len(res) > 0) || f.Secondary == nil {
		return res, err
	}
	more, serr := f.Secondary.Search(ctx, query, lat, lon, radius, limit, now)
	if serr != nil || len(more) == 0 {
		return res, err
	}
	return more, nil
}
