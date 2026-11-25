package ticketon

import (
	"context"
	"fmt"
)

// SessionInfo is GET /event-widget/v1/session/{id}/info — session metadata
// that isn't part of the hall plan itself (max tickets per order, age
// rating, format/language). Tariffs/pricing also lives here, but HallPlan
// pulls pricing from Dynamic instead (see its doc comment) since that's the
// one call already fetched together with seat occupancy.
type SessionInfo struct {
	SessionID         int    `json:"session_id"`
	Status            string `json:"status"`
	MaxTicketsPerUser int    `json:"-"`
	Format            string `json:"format"`
	Language          string `json:"language"`
	MinAge            int    `json:"min_age"`
	HallVersionID     int    `json:"-"`
}

func (c *Client) SessionInfo(ctx context.Context, sessionID int) (SessionInfo, error) {
	var raw struct {
		SessionID     int    `json:"session_id"`
		Status        string `json:"status"`
		MaxPerOrder   int    `json:"max_tickets_per_order"`
		Format        string `json:"format"`
		Language      string `json:"language"`
		MinAge        int    `json:"min_age"`
		HallVersionID int    `json:"hall_version_id"`
	}
	u := fmt.Sprintf("%s/event-widget/v1/session/%d/info", c.BaseURL, sessionID)
	if err := c.get(ctx, u, &raw); err != nil {
		return SessionInfo{}, err
	}
	return SessionInfo{
		SessionID: raw.SessionID, Status: raw.Status, MaxTicketsPerUser: raw.MaxPerOrder,
		Format: raw.Format, Language: raw.Language, MinAge: raw.MinAge, HallVersionID: raw.HallVersionID,
	}, nil
}

// Seat is one seat in a HallPlan, joined from the widget (geometry) and
// dynamic (occupancy/price) endpoints by SeatSKU — the id Reserve will need
// once that part of this package exists.
type Seat struct {
	SeatSKU int
	// SectorID is required by CreateCheckout's own seat selection — the API
	// only carries it at the sector level (sectors[].seats[]), never per
	// seat, so it's threaded through from there when the plan is built.
	SectorID int
	Row      string
	Place    string
	X, Y     int
	TariffID int
	// FreeSlots mirrors the API field name directly rather than collapsing
	// it into a bool: 0 is the only "taken" value seen so far, but nothing
	// here would break if a seat could hold more than one slot (e.g. a
	// couch/sofa seat sold as a pair) — Free() is the one place that
	// decision is made.
	FreeSlots int
}

func (s Seat) Free() bool { return s.FreeSlots > 0 }

// Discount is one ticket type ("Взрослый", "Студенческий", …) sellable for
// a tariff — ParentPrice is the base price, Price is what the person
// actually pays (includes the service fee); both are kept since kino.kz's
// own equivalent only exposes one and it was unclear up front which a UI
// should show, so Ticketon's richer response is preserved here.
type Discount struct {
	TariffID    int
	Category    string // "standard", "student", "child", "senior", "concession"
	Name        string // localized_name: "Взрослый", "Студенческий", …
	ParentPrice int
	Price       int // price_with_service_fee
}

type HallPlan struct {
	SessionID     int
	HallVersionID int
	Seats         []Seat
	Discounts     []Discount
}

// Seat looks up one seat by its row and seat-number labels (both the raw
// strings the site itself uses).
func (p HallPlan) Seat(row, place string) (Seat, bool) {
	for _, s := range p.Seats {
		if s.Row == row && s.Place == place {
			return s, true
		}
	}
	return Seat{}, false
}

// DiscountsFor returns the sellable ticket types for seat's tariff, skipping
// any category the session doesn't actually sell (price_info.type=="none").
func (p HallPlan) DiscountsFor(seat Seat) []Discount {
	var out []Discount
	for _, d := range p.Discounts {
		if d.TariffID == seat.TariffID {
			out = append(out, d)
		}
	}
	return out
}

type widgetSeat struct {
	SeatSKU  int    `json:"seat_sku_id"`
	Row      string `json:"row"`
	Num      string `json:"num"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	SectorID int    `json:"-"` // not in the JSON itself — copied from the parent sector below
}

// hallWidget is GET /event-widget/v2/session/{id}/widget — the hall's static
// seat geometry (row/number/x/y), unaffected by occupancy or price; it only
// changes if the venue physically rearranges the hall (hall_version_id).
// sector_id lives on the sector object, not each seat — copied onto every
// seat here since CreateCheckout needs it per seat.
func (c *Client) hallWidget(ctx context.Context, sessionID int) (hallVersionID int, seats []widgetSeat, err error) {
	var raw struct {
		HallVersionID int `json:"hall_version_id"`
		Sectors       []struct {
			ID    int          `json:"id"`
			Seats []widgetSeat `json:"seats"`
		} `json:"sectors"`
	}
	u := fmt.Sprintf("%s/event-widget/v2/session/%d/widget", c.BaseURL, sessionID)
	if err := c.get(ctx, u, &raw); err != nil {
		return 0, nil, err
	}
	for _, sector := range raw.Sectors {
		for _, s := range sector.Seats {
			s.SectorID = sector.ID
			seats = append(seats, s)
		}
	}
	return raw.HallVersionID, seats, nil
}

type dynamicSeat struct {
	SeatSKU   int `json:"seat_sku_id"`
	FreeSlots int `json:"free_slots"`
	TariffID  int `json:"tariff_id"`
}

// hallDynamic is GET /event-widget/v2/session/{id}/dynamic — the live part:
// which seats are still free and what each tariff currently charges. The
// site itself polls this periodically; HallPlan calls it once, fresh, right
// when it's needed.
func (c *Client) hallDynamic(ctx context.Context, sessionID int) (seats []dynamicSeat, discounts []Discount, err error) {
	var raw struct {
		Tariffs []struct {
			TariffID  int `json:"tariff_id"`
			PriceInfo []struct {
				Category    string `json:"category"`
				Type        string `json:"type"` // "price" or "none" (not sold)
				Price       int    `json:"price"`
				WithFee     int    `json:"price_with_service_fee"`
				LocalizedNm string `json:"localized_name"`
			} `json:"price_info"`
		} `json:"tariffs"`
		Sectors []struct {
			Seats []dynamicSeat `json:"seats"`
		} `json:"sectors"`
	}
	u := fmt.Sprintf("%s/event-widget/v2/session/%d/dynamic", c.BaseURL, sessionID)
	if err := c.get(ctx, u, &raw); err != nil {
		return nil, nil, err
	}
	for _, t := range raw.Tariffs {
		for _, p := range t.PriceInfo {
			if p.Type != "price" {
				continue
			}
			discounts = append(discounts, Discount{
				TariffID: t.TariffID, Category: p.Category, Name: p.LocalizedNm,
				ParentPrice: p.Price, Price: p.WithFee,
			})
		}
	}
	for _, sector := range raw.Sectors {
		seats = append(seats, sector.Seats...)
	}
	return seats, discounts, nil
}

// HallPlan builds the full seat map for one session: geometry from
// hallWidget joined with live occupancy/pricing from hallDynamic by
// SeatSKU. A seat present in the widget but missing from dynamic (seen on
// no real response so far, but nothing rules it out) is dropped rather than
// guessed at.
func (c *Client) HallPlan(ctx context.Context, sessionID int) (HallPlan, error) {
	hallVersionID, widgetSeats, err := c.hallWidget(ctx, sessionID)
	if err != nil {
		return HallPlan{}, err
	}
	dynSeats, discounts, err := c.hallDynamic(ctx, sessionID)
	if err != nil {
		return HallPlan{}, err
	}
	bySKU := make(map[int]dynamicSeat, len(dynSeats))
	for _, s := range dynSeats {
		bySKU[s.SeatSKU] = s
	}
	plan := HallPlan{SessionID: sessionID, HallVersionID: hallVersionID, Discounts: discounts}
	for _, w := range widgetSeats {
		d, ok := bySKU[w.SeatSKU]
		if !ok {
			continue
		}
		plan.Seats = append(plan.Seats, Seat{
			SeatSKU: w.SeatSKU, SectorID: w.SectorID, Row: w.Row, Place: w.Num, X: w.X, Y: w.Y,
			TariffID: d.TariffID, FreeSlots: d.FreeSlots,
		})
	}
	return plan, nil
}
