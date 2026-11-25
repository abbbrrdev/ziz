package kino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/browser"
)

// Booking talks to the AUTHENTICATED part of kino.kz: the hall plan, seat
// reservation and order creation. Unlike the rest of this package (Movies,
// Sessions — anonymous, plain net/http), every call here needs a
// browser.Session that is actually logged into a person's kino.kz account —
// there is no password to send on this site at all, only a one-time
// phone/email code behind a CAPTCHA, so the login itself always happens
// live, by the person, inside that browser session (see internal/app's
// kino booking session cache). These calls then run via Session.FetchJSON
// (fetch() executed on the already-logged-in page) rather than Go's net/http,
// so the browser's own session cookies are attached automatically.

// ErrNotLoggedIn means the hall-plan call couldn't find a stored access
// token on the page — the caller should offer the person a live-view link to
// log in (see internal/app/browser_web.go) and retry afterward.
var ErrNotLoggedIn = errors.New("kino.kz: not logged in (no access token found on the page)")

// salesClosedMarker is kino.kz's own ticket-page banner when the cinema has
// closed sales for a showtime entirely — distinct from a seat merely being
// taken, and shown regardless of login state. Catching it before the hall
// plan request (which needs a token) avoids walking the person through a
// live-view login that can never end in a seat map anyway.
const salesClosedMarker = "Продажа на этот сеанс закрыта"

// SalesClosed reports whether a ticket page's visible text is kino.kz's own
// "cinema closed sales for this showtime" banner.
func SalesClosed(visibleText string) bool {
	return strings.Contains(visibleText, salesClosedMarker)
}

type Seat struct {
	ID          string `json:"id"`
	Row         string `json:"row"`
	Place       string `json:"place"`
	X, Y        int    `json:"-"`
	PlaceTypeID string `json:"place_type_id"`
	ZoneName    string `json:"zone_name"`
	// Status is the raw status code the site returns; 1 means free. Any
	// other value (taken, held, disabled, …) is treated as unavailable —
	// kino.kz doesn't document the rest of the enum anywhere we could find.
	Status int `json:"status"`
}

func (s Seat) Free() bool { return s.Status == 1 }

// Discount is one selectable ticket type ("Взрослый", "Студенческий", …) for
// a zone. ReserveRequest.Seats references one of these by DiscountID.
type Discount struct {
	DiscountID  string `json:"discount_id"`
	Name        string `json:"discount_name"`
	Price       int    `json:"discount_price"`
	PlaceTypeID string `json:"place_type_id"`
	ZoneID      string `json:"zone_id"`
}

type HallPlan struct {
	SeanceID    string `json:"seance_id"`
	HallName    string `json:"hall_name"`
	TheatreName string `json:"theatre_name"`
	// TheatreID is confusingly what createInvoice's own ticket object calls
	// "hall" (see InvoiceTicket.Hall) — copied verbatim from the one real
	// request we observed; it is NOT the same id as any individual Seat.
	TheatreID int `json:"theatre_id"`
	// SeanceAt is "seance_time" as the site sends it — naive, no timezone
	// marker, observed as "2026-11-22 14:00:00" — assumed to be Almaty local
	// time (every kino.kz city is in Kazakhstan); parse it with the server's
	// own configured location, not time.Local.
	SeanceAt  string     `json:"seance_time"`
	Capacity  int        `json:"-"`
	Seats     []Seat     `json:"-"`
	Discounts []Discount `json:"discounts"`
}

// SeanceDateLayout is the naive-local-time layout HallPlan.SeanceAt comes in.
const SeanceDateLayout = "2006-01-02 15:04:05"

// authHeaderValue returns a ready-to-send "Authorization" header value for
// api.kino.kz. Prefers Session.CapturedAuthHeader — passively sniffed from a
// real request the page itself already made with a working token, so it
// doesn't matter where or whether the site persists that token to storage —
// and falls back to the FindStoredJWT heuristic (a page that hasn't made any
// api.kino.kz request yet this session, e.g. right after Navigate, won't
// have anything captured; some sites may also keep the token in storage
// without ever letting this capture see it, though none confirmed so far).
func authHeaderValue(ctx context.Context, sess *browser.Session) (string, error) {
	if captured, ok := sess.CapturedAuthHeader("api.kino.kz"); ok && captured != "" {
		return captured, nil
	}
	token, err := sess.FindStoredJWT(ctx)
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", nil
	}
	return "Bearer " + token, nil
}

// HallPlan reads the seat map and ticket prices for one session. client is
// the person's own phone number (from their kino.kz profile) — the site
// requires it as a query parameter; pass "" if unknown, most seances still
// answer.
func (c *Client) HallPlan(ctx context.Context, sess *browser.Session, cityID, seanceID int, clientPhone string) (HallPlan, error) {
	auth, err := authHeaderValue(ctx, sess)
	if err != nil {
		return HallPlan{}, err
	}
	if auth == "" {
		return HallPlan{}, ErrNotLoggedIn
	}
	u := fmt.Sprintf("https://api.kino.kz/new-mediator/seances/hall-plan-prices?city_id=%d&seance_id=%d&client=%s", cityID, seanceID, url.QueryEscape(clientPhone))
	resp, err := sess.FetchJSON(ctx, "GET", u, map[string]string{"Authorization": auth, "Accept-Language": "ru"}, nil)
	if err != nil {
		return HallPlan{}, err
	}
	if !resp.OK {
		if resp.Status == 401 || resp.Status == 403 {
			return HallPlan{}, ErrNotLoggedIn
		}
		return HallPlan{}, fmt.Errorf("kino.kz: hall plan HTTP %d: %s", resp.Status, truncate(resp.Body, 300))
	}
	var out struct {
		Message string `json:"message"`
		Result  struct {
			SeanceID    string `json:"seance_id"`
			HallName    string `json:"hall_name"`
			TheatreName string `json:"theatre_name"`
			TheatreID   int    `json:"theatre_id"`
			SeanceTime  string `json:"seance_time"`
			HallPlan    struct {
				Capacity int `json:"capacity"`
				Places   []struct {
					ID          string `json:"id"`
					Row         string `json:"row"`
					Place       string `json:"place"`
					X           int    `json:"x"`
					Y           int    `json:"y"`
					PlaceTypeID string `json:"place_type_id"`
					ZoneName    string `json:"zone_name"`
					Status      int    `json:"status"`
				} `json:"places"`
			} `json:"hall_plan"`
			Discounts []Discount `json:"discounts"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		return HallPlan{}, fmt.Errorf("kino.kz: decode hall plan: %w", err)
	}
	plan := HallPlan{SeanceID: out.Result.SeanceID, HallName: out.Result.HallName, TheatreName: out.Result.TheatreName, TheatreID: out.Result.TheatreID, SeanceAt: out.Result.SeanceTime, Capacity: out.Result.HallPlan.Capacity, Discounts: out.Result.Discounts}
	for _, p := range out.Result.HallPlan.Places {
		plan.Seats = append(plan.Seats, Seat{ID: p.ID, Row: p.Row, Place: p.Place, X: p.X, Y: p.Y, PlaceTypeID: p.PlaceTypeID, ZoneName: p.ZoneName, Status: p.Status})
	}
	return plan, nil
}

// DiscountsFor returns the ticket-type options sellable for seat. The one
// real response seen had a single zone, where seat.PlaceTypeID equalled both
// Discount.ZoneID and Discount.PlaceTypeID — so it's unconfirmed which of the
// two is the actual join key on a multi-zone hall (VIP vs standard rows);
// this tries ZoneID first (what the site's own help text implies) and falls
// back to PlaceTypeID.
func (p HallPlan) DiscountsFor(seat Seat) []Discount {
	var out []Discount
	for _, d := range p.Discounts {
		if d.ZoneID == seat.PlaceTypeID {
			out = append(out, d)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, d := range p.Discounts {
		if d.PlaceTypeID == seat.PlaceTypeID {
			out = append(out, d)
		}
	}
	return out
}

// Seat looks up one seat by row and place label (both the raw string labels
// the site uses, e.g. "5" and "8" — not an index).
func (p HallPlan) Seat(row, place string) (Seat, bool) {
	for _, s := range p.Seats {
		if s.Row == row && s.Place == place {
			return s, true
		}
	}
	return Seat{}, false
}

type ReserveSeat struct {
	DiscountID   string `json:"discount_id"`
	DiscountName string `json:"discount_name"`
	Place        string `json:"place"`
	PlaceID      string `json:"place_id"`
	PlaceTypeID  string `json:"place_type_id"`
	Price        int    `json:"price"`
	PriceIndex   int    `json:"priceIndex"`
	Row          string `json:"row"`
}

type ReserveRequest struct {
	Amount   int           `json:"amount"`
	CinemaID int           `json:"cinema_id"`
	SeanceID int           `json:"seance_id"`
	Seats    []ReserveSeat `json:"seats"`
}

type ReserveResult struct {
	ReservationID     string `json:"reservation_id"`
	ReservationNumber string `json:"reservation_number"`
	Amount            int    `json:"amount"`
}

// Reserve holds one or more seats for ~5 minutes (the site's own TTL — see
// UnpaidInvoices) so an order can be created for them. The seat(s) must
// currently show Free() in a HallPlan read moments earlier; kino.kz itself
// rejects an already-taken seat.
func (c *Client) Reserve(ctx context.Context, sess *browser.Session, req ReserveRequest) (ReserveResult, error) {
	var out ReserveResult
	err := c.trpcPost(ctx, sess, "mediator.reserveSeance", req, &out)
	return out, err
}

// InvoiceTicket is one seat inside CreateInvoiceRequest. Hall is really
// HallPlan.TheatreID, not a per-hall id (see its doc comment) — that's what
// the site itself sends. Level and MovieFormat are copied verbatim from the
// one real (non-presale, 2D) booking this was built against, where they were
// always 1 and "PRESALE" respectively regardless of the actual movie/format —
// unconfirmed whether other values matter; flag it if an order ever fails
// validation on either field.
type InvoiceTicket struct {
	AgeRestriction string `json:"age_restriction"`
	Hall           int    `json:"hall"`
	HallName       string `json:"hall_name"`
	Level          int    `json:"level"`
	MovieFormat    string `json:"movie_format"`
	MovieName      string `json:"movie_name"`
	Place          int    `json:"place"`
	Row            int    `json:"row"`
	Theatre        string `json:"theatre"`
	TheatreAddress string `json:"theatre_address"`
}

type CreateInvoiceRequest struct {
	Date              time.Time       `json:"date"`
	ReservationID     string          `json:"reservation_id"`
	ReservationNumber string          `json:"reservation_number"`
	Platform          string          `json:"platform"`    // "web_mobile", matching the site
	EntryPoint        string          `json:"entry_point"` // "kino.kz"
	Amount            int             `json:"amount"`
	SessionID         string          `json:"session_id"`
	Tickets           []InvoiceTicket `json:"tickets"`
	Version           string          `json:"version"` // "v1.0"
}

type Invoice struct {
	ID            int    `json:"id"`
	Amount        int    `json:"amount"`
	SessionID     string `json:"session_id"`
	ReservationID string `json:"reservation_id"`
}

// CreateInvoice turns a successful Reserve into an actual order. The
// resulting Invoice.ID is the last segment of the checkout link the person
// finishes payment at — see CheckoutURL.
func (c *Client) CreateInvoice(ctx context.Context, sess *browser.Session, req CreateInvoiceRequest) (Invoice, error) {
	var out struct {
		Invoice Invoice `json:"invoice"`
	}
	err := c.trpcPost(ctx, sess, "kinoTickets.createInvoice", req, &out)
	return out.Invoice, err
}

// CheckoutURL is the link the person opens themselves to see the order and
// pay — Ziz never navigates here on their behalf.
func (c *Client) CheckoutURL(movieID, seanceID, invoiceID, cinemaID, city int) string {
	return fmt.Sprintf("%s/ru/movie/%d/tickets/%d/checkout/%d?backUrl=%%2Fmovie%%2F%d&cinemaId=%d&cityId=%d", c.BaseURL, movieID, seanceID, invoiceID, movieID, cinemaID, city)
}

// CancelInvoice releases a reservation that hasn't been paid — kino.kz would
// release it on its own after the 5-minute hold anyway (see UnpaidInvoices),
// but calling this frees the seat for others immediately when the person
// says they changed their mind.
func (c *Client) CancelInvoice(ctx context.Context, sess *browser.Session, invoiceID int, reservationID string, seanceID int) error {
	body := struct {
		ID            int    `json:"id"`
		ReservationID string `json:"reservation_id"`
		SessionID     int    `json:"session_id"`
	}{ID: invoiceID, ReservationID: reservationID, SessionID: seanceID}
	var out struct{}
	return c.trpcPost(ctx, sess, "kinoTickets.deleteInvoice", body, &out)
}

type UnpaidInvoice struct {
	ID            int       `json:"id"`
	Amount        int       `json:"amount"`
	Date          time.Time `json:"date"`
	SessionID     string    `json:"session_id"`
	ReservationID string    `json:"reservation_id"`
	CreatedAt     time.Time `json:"created_at"`
	// BookingTime is when the hold expires — the site calls it that, we keep
	// the name so this lines up with what was actually observed on the wire.
	BookingTime time.Time `json:"booking_time"`
	Paid        bool      `json:"paid"`
	Canceled    bool      `json:"canceled"`
}

// Expired reports whether this hold's 5-minute window has already passed.
func (u UnpaidInvoice) Expired(now time.Time) bool { return now.After(u.BookingTime) }

// UnpaidInvoices lists this person's hanging reservations — kino.kz itself
// calls this on every purchase page load to find one left over from an
// earlier attempt; useful here to avoid starting a second reservation while
// one is already open, and to report its remaining time.
func (c *Client) UnpaidInvoices(ctx context.Context, sess *browser.Session) ([]UnpaidInvoice, error) {
	u := fmt.Sprintf("%s/api/trpc/kinoTickets.getUnpaid?batch=1&input=%s", c.BaseURL, url.QueryEscape(`{"0":{"json":null,"meta":{"values":["undefined"],"v":1}}}`))
	resp, err := sess.FetchJSON(ctx, "GET", u, nil, nil)
	if err != nil {
		return nil, err
	}
	var out []UnpaidInvoice
	if err := decodeTRPCBatch([]byte(resp.Body), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// trpcPost sends one tRPC procedure as a single-element batch POST, executed
// from inside the already-logged-in page (see FetchJSON) so the site's own
// session cookie is attached the same way it would be for a click on the
// real page.
func (c *Client) trpcPost(ctx context.Context, sess *browser.Session, proc string, input any, out any) error {
	u := fmt.Sprintf("%s/api/trpc/%s?batch=1", c.BaseURL, proc)
	body := map[string]any{"0": map[string]any{"json": input}}
	resp, err := sess.FetchJSON(ctx, "POST", u, nil, body)
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("kino.kz: %s HTTP %d: %s", proc, resp.Status, truncate(resp.Body, 300))
	}
	return decodeTRPCBatch([]byte(resp.Body), out)
}

// decodeTRPCBatch unwraps a single-procedure tRPC batch response the same
// way Client.do does for the anonymous GET endpoints, into the procedure's
// own result object.
func decodeTRPCBatch(body []byte, out any) error {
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
	var envelope struct {
		Message string          `json:"message"`
		Status  bool            `json:"status"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(batch[0].Result.Data.JSON, &envelope); err != nil {
		return fmt.Errorf("kino.kz: decode envelope: %w", err)
	}
	if !envelope.Status {
		return fmt.Errorf("kino.kz: %s", truncate(envelope.Message, 300))
	}
	if envelope.Result == nil {
		return nil
	}
	return json.Unmarshal(envelope.Result, out)
}
