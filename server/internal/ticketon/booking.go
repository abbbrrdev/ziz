package ticketon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/browser"
)

// ErrPhoneFieldNotFound/ErrOTPFieldNotFound are sentinel errors (not just
// strings) so internal/app can tell "the UI-driven heuristic found nothing"
// apart from any other failure and react — e.g. by logging page diagnostics
// to help fix the heuristic, see ticketonBookingManager.SendCode/VerifyCode.
var (
	ErrPhoneFieldNotFound = errors.New("ticketon.kz: не нашёл поле телефона на странице входа")
	ErrOTPFieldNotFound   = errors.New("ticketon.kz: не нашёл поле кода на странице входа")
)

// Booking talks to the AUTHENTICATED part of ticketon.kz: login, reserving a
// seat (as part of creating a checkout) and reading back the payment link.
// Unlike catalog.go/sessions.go/hallplan.go (plain net/http, no login
// needed), every call here runs through a real browser.Session via
// FetchJSON — same reasoning as internal/kino/booking.go: ticketon.kz has no
// password either (phone + one-time code, sent over WhatsApp in the one
// capture seen so far — see docs/architecture/ticketon.md), and the session
// it sets (a plain cookie, see VerifyOTP) only means anything inside the
// browser that actually logged in.

// csrfHeaders reads the csrf_token cookie (set once the browser has loaded
// ticketon.kz, see ensureOnSite in internal/app) and echoes it as
// X-CSRF-Token — the same double-submit check CreateCheckout already needed,
// which turns out to gate every mutating APIGW call, not just checkout: a
// live test without it got back "APIGW client: missing CSRF token in
// header" from send-otp.
func csrfHeaders(ctx context.Context, sess *browser.Session) (map[string]string, error) {
	csrf, err := sess.Cookie(ctx, "csrf_token")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	if csrf != "" {
		headers["X-CSRF-Token"] = csrf
	}
	return headers, nil
}

// SendOTP asks ticketon.kz to send a one-time code to phone (E.164, e.g.
// "+77011234567"). Channels reports where the site actually sent it, scraped
// best-effort from the page's own text after submit (see below for why this
// no longer parses a JSON response).
//
// UNVERIFIED (24.11.2026): this used to POST idp/v2/send-otp directly via
// FetchJSON, which a live test found ticketon.kz rejects with HTTP 401
// UNAUTHORIZED — almost certainly Cloudflare Turnstile on the real phone
// form, which a hand-built request never gives a chance to run. This version
// drives the actual page instead (browser.Session.SubmitPhoneLogin: real
// keyboard input, real button click — see internal/browser/session_login_otp.go),
// so the page's own JS (Turnstile included) sees a normal interaction. Still
// no guarantee it passes: Cloudflare separately fingerprints headless+CDP
// automation regardless of how human the interaction looks, and the actual
// markup (login trigger, phone field) was never inspected — only ticketon.kz's
// network traffic was (via HAR). If the live test shows SubmitPhoneLogin
// returning false, the heuristics in session_login_otp.go need adjusting
// against the real DOM, not this file.
func (c *Client) SendOTP(ctx context.Context, sess *browser.Session, phone string) (channels []string, err error) {
	ok, err := sess.SubmitPhoneLogin(ctx, phone)
	if err != nil {
		return nil, fmt.Errorf("ticketon.kz: submit phone: %w", err)
	}
	if !ok {
		return nil, ErrPhoneFieldNotFound
	}
	text, err := sess.VisibleText(ctx)
	if err != nil {
		return nil, nil // code was likely sent; just can't report where
	}
	return scrapeOTPChannels(text), nil
}

func scrapeOTPChannels(pageText string) []string {
	var channels []string
	lower := strings.ToLower(pageText)
	if strings.Contains(lower, "whatsapp") {
		channels = append(channels, "whatsapp")
	}
	if strings.Contains(lower, "смс") || strings.Contains(lower, "sms") {
		channels = append(channels, "sms")
	}
	return channels
}

// VerifyOTP submits the code the person read back to Ziz by driving the real
// OTP field (browser.Session.SubmitOTPCode), same reasoning as SendOTP above.
// Success is judged from the session_id cookie afterward, not from the
// submit itself — a wrong code still "submits" fine from the page's
// perspective. On success ticketon.kz's own session cookie is already on
// sess; there is nothing further to store on our side; the browser.Session
// itself is the credential from here on, exactly like internal/kino's
// logged-in sessions.
func (c *Client) VerifyOTP(ctx context.Context, sess *browser.Session, phone, otp string) error {
	ok, err := sess.SubmitOTPCode(ctx, otp)
	if err != nil {
		return fmt.Errorf("ticketon.kz: submit code: %w", err)
	}
	if !ok {
		return ErrOTPFieldNotFound
	}
	id, err := sess.Cookie(ctx, "session_id")
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("ticketon.kz: код не подошёл или вход не завершился")
	}
	return nil
}

// LoggedIn reports whether sess currently holds a ticketon.kz session —
// cheaper than attempting a checkout and finding out from a 401.
func (c *Client) LoggedIn(ctx context.Context, sess *browser.Session) (bool, error) {
	id, err := sess.Cookie(ctx, "session_id")
	return id != "", err
}

// CheckoutSeat is one seat in a CreateCheckout request — the exact same
// shape kino.kz-style places/tariffs take in the anonymous
// /checkout/new?...&seats=[...] URL, just POSTed once logged in instead.
type CheckoutSeat struct {
	ID            string `json:"id"`
	PriceCategory string `json:"price_category"`
	Quantity      int    `json:"quantity"`
	SectorID      string `json:"sector_id"`
	TariffID      string `json:"tariff_id"`
	Type          string `json:"type"`
}

type CheckoutRequest struct {
	EventID   int            `json:"event_id"`
	HallID    int            `json:"hall_id"`
	SessionID int            `json:"session_id"`
	VenueID   int            `json:"venue_id"`
	Seats     []CheckoutSeat `json:"seats"`
}

// CreateCheckout reserves the seat(s) and creates an order, holding the seat
// for a few minutes (see CheckoutStatus.ExpiresAt). Needs csrf_token read
// back from the page's own cookie jar and echoed as X-CSRF-Token — a
// double-submit CSRF check, not an auth token; the session_id cookie (set by
// VerifyOTP) rides along with the request automatically since FetchJSON runs
// fetch() inside the page itself.
func (c *Client) CreateCheckout(ctx context.Context, sess *browser.Session, req CheckoutRequest) (checkoutID string, err error) {
	headers, err := csrfHeaders(ctx, sess)
	if err != nil {
		return "", err
	}
	resp, err := sess.FetchJSON(ctx, "POST", c.BaseURL+"/checkout/v1/checkout", headers, req)
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("ticketon.kz: create checkout HTTP %d: %s", resp.Status, truncate(resp.Body, 300))
	}
	var out struct {
		CheckoutID string `json:"checkout_id"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		return "", fmt.Errorf("ticketon.kz: decode checkout: %w", err)
	}
	return out.CheckoutID, nil
}

// CheckoutSeatPrice is one reserved seat's final price, from Checkout's own
// "calculation" — Row/Place match HallPlan.Seat's labels.
type CheckoutSeatPrice struct {
	Row           string
	Place         string
	PriceCategory string
	TariffName    string
	FinalPrice    int
}

// Checkout is GET /checkout/v1/checkout/{id} — the order's current state.
// PayLink only appears once Status reaches "checkout_payment_pending" (not
// present right after CreateCheckout, which only returns "checkout_created")
// — see docs/architecture/ticketon.md for exactly when that happens; poll
// this until PayLink is non-empty rather than assuming one call is enough.
type Checkout struct {
	ID          string
	Status      string
	OrderID     string
	InvoiceID   string
	PayLink     string
	TotalAmount int
	ExpiresAt   string
	Seats       []CheckoutSeatPrice
}

func (c *Client) GetCheckout(ctx context.Context, sess *browser.Session, checkoutID string) (Checkout, error) {
	resp, err := sess.FetchJSON(ctx, "GET", c.BaseURL+"/checkout/v1/checkout/"+checkoutID, nil, nil)
	if err != nil {
		return Checkout{}, err
	}
	if !resp.OK {
		return Checkout{}, fmt.Errorf("ticketon.kz: get checkout HTTP %d: %s", resp.Status, truncate(resp.Body, 300))
	}
	var raw struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		OrderID     string `json:"order_id"`
		InvoiceID   string `json:"invoice_id"`
		PayLink     string `json:"pay_link"`
		TotalAmount int    `json:"total_amount"`
		ExpiresAt   string `json:"expires_at"`
		Calculation struct {
			Seats []struct {
				Row           string `json:"row"`
				Number        string `json:"number"`
				PriceCategory string `json:"price_category"`
				TariffName    string `json:"tariff_name"`
				FinalPrice    int    `json:"final_price"`
			} `json:"seats"`
		} `json:"calculation"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &raw); err != nil {
		return Checkout{}, fmt.Errorf("ticketon.kz: decode checkout: %w", err)
	}
	seats := make([]CheckoutSeatPrice, len(raw.Calculation.Seats))
	for i, s := range raw.Calculation.Seats {
		seats[i] = CheckoutSeatPrice{
			Row: s.Row, Place: s.Number, PriceCategory: s.PriceCategory,
			TariffName: s.TariffName, FinalPrice: s.FinalPrice,
		}
	}
	return Checkout{
		ID: raw.ID, Status: raw.Status, OrderID: raw.OrderID, InvoiceID: raw.InvoiceID,
		PayLink: raw.PayLink, TotalAmount: raw.TotalAmount, ExpiresAt: raw.ExpiresAt, Seats: seats,
	}, nil
}
