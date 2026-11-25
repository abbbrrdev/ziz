package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/ticketon"
)

// setupTicketonBooking wires the manager into a and ag when
// ZIZ_TICKETON_BOOKING=on — kept out of main.go's own setup function per the
// project's own rule against growing that file further.
func setupTicketonBooking(a *app, ag *agent.Agent, cfg *config.Config) {
	if !cfg.TicketonBooking {
		return
	}
	mgr := newTicketonBookingManager(a)
	a.ticketonBookingMgr = mgr
	ag.SetTicketonBooking(mgr)
}

// ticketonSessionIdleTimeout mirrors kinoSessionIdleTimeout — see its own
// doc comment.
const ticketonSessionIdleTimeout = 20 * time.Minute

// ticketonBookingManager implements agent.TicketonBooking. One dedicated
// browser.Session per owner (profile key "ticketon:"+owner, separate from
// both web_task's and kino's own profiles) — same reasoning as
// kinoBookingManager, except there is no live-view plumbing here at all:
// login types the phone/code itself (see SendCode/VerifyCode) and the
// payment link needs no session of ours to work (see
// docs/architecture/ticketon.md).
type ticketonBookingManager struct {
	a      *app
	tkt    *ticketon.Client
	router router
	// runner is the computer-use model that clicks the real ticketon.kz seat
	// map and login UI by looking at screenshots — see ticketonvision.go for
	// why (CSS-selector heuristics couldn't find ticketon.kz's seat cells or
	// buy button at all; their class names are opaque/hashed). Built lazily
	// by visionRunner() since it needs a.cfg, not available at struct
	// construction time in newTicketonBookingManager.
	runner *desktop.OpenAIRunner

	mu       sync.Mutex
	sessions map[string]*browser.Session
	lastUsed map[string]time.Time
}

func newTicketonBookingManager(a *app) *ticketonBookingManager {
	return &ticketonBookingManager{a: a, tkt: ticketon.New(), sessions: map[string]*browser.Session{}, lastUsed: map[string]time.Time{}}
}

func (m *ticketonBookingManager) session(ctx context.Context, owner string) (*browser.Session, error) {
	m.mu.Lock()
	if s, ok := m.sessions[owner]; ok {
		m.lastUsed[owner] = m.a.now()
		m.mu.Unlock()
		return s, nil
	}
	m.mu.Unlock()

	s, err := browser.Start(ctx, m.a.cfg.BrowserBin, m.a.cfg.DataDir, "ticketon:"+owner, m.a.cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.sessions[owner] = s
	m.lastUsed[owner] = m.a.now()
	m.mu.Unlock()
	return s, nil
}

// ensureOnSite makes sure sess has ticketon.kz loaded at least once — needed
// before any cookie read (csrf_token, session_id) or fetch() call, both of
// which only make sense once the page's own origin is actually ticketon.kz.
func (m *ticketonBookingManager) ensureOnSite(ctx context.Context, sess *browser.Session) error {
	if cur, err := sess.URL(ctx); err == nil && strings.Contains(cur, "ticketon.kz") {
		return nil
	}
	return sess.Navigate(ctx, "https://ticketon.kz/")
}

func (m *ticketonBookingManager) LoggedIn(ctx context.Context, owner string) (bool, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return false, err
	}
	if err := m.ensureOnSite(ctx, sess); err != nil {
		return false, err
	}
	return m.tkt.LoggedIn(ctx, sess)
}

func (m *ticketonBookingManager) SendCode(ctx context.Context, owner, phone string) ([]string, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	if err := m.ensureOnSite(ctx, sess); err != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz page didn't load: %w", err)
	}
	channels, err := m.tkt.SendOTP(ctx, sess, phone)
	if errors.Is(err, ticketon.ErrPhoneFieldNotFound) {
		m.logInputDiagnostics(ctx, sess, "send-otp")
		return m.sendPhoneByVision(ctx, sess, phone)
	}
	return channels, err
}

func (m *ticketonBookingManager) VerifyCode(ctx context.Context, owner, phone, code string) error {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	err = m.tkt.VerifyOTP(ctx, sess, phone, code)
	if errors.Is(err, ticketon.ErrOTPFieldNotFound) {
		m.logInputDiagnostics(ctx, sess, "login-otp")
		return m.sendCodeByVision(ctx, sess, code)
	}
	return err
}

// logInputDiagnostics is a one-off aid for fixing SubmitPhoneLogin/
// SubmitOTPCode's field-finding heuristics (internal/browser/session_login_otp.go)
// against the real ticketon.kz markup, which was never inspected directly —
// only its network traffic (via HAR). Remove once those heuristics are
// confirmed working against a real login, or once the whole automated-login
// attempt is abandoned in favor of the link-only fallback (see
// docs/architecture/ticketon.md).
func (m *ticketonBookingManager) logInputDiagnostics(ctx context.Context, sess *browser.Session, step string) {
	desc, err := sess.DescribeVisibleInputs(ctx)
	if err != nil {
		m.a.log.Warn("ticketon login: describe inputs failed", "step", step, "err", err)
		return
	}
	m.a.log.Warn("ticketon login: field not found", "step", step, "page", desc)
}

func (m *ticketonBookingManager) Seats(ctx context.Context, owner string, in agent.TicketonSeatsInput) (agent.TicketonSeatsResult, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return agent.TicketonSeatsResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	// The interactive seat picker (colourful hall, same one a person sees
	// themselves) lives on this page — confirmed from a real referrer header,
	// not guessed — and needs no login, unlike checkout. The model only ever
	// carries event_id (from ticketon_sessions), so the slug is resolved here
	// rather than threaded through every tool call — a separately-filtered
	// ticketon_movies lookup could fail even when event_id is valid (seen in
	// practice: a city's catalog listing didn't carry a movie whose sessions
	// in that very city had just been fetched successfully).
	slug, err := m.tkt.EventSlug(ctx, in.EventID)
	if err != nil {
		return agent.TicketonSeatsResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't determine session page: %w", err)
	}
	pageURL := fmt.Sprintf("https://ticketon.kz/cinema/event/%s/session/%d", slug, in.SessionID)
	if err := sess.Navigate(ctx, pageURL); err != nil {
		return agent.TicketonSeatsResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz page didn't load: %w", err)
	}
	plan, err := m.tkt.HallPlan(ctx, in.SessionID)
	if err != nil {
		return agent.TicketonSeatsResult{}, err
	}
	discounts := make([]agent.TicketonDiscount, len(plan.Discounts))
	for i, d := range plan.Discounts {
		discounts[i] = agent.TicketonDiscount{Category: d.Category, Name: d.Name, Price: d.Price}
	}
	shown := m.sendSeatScreenshot(ctx, sess, owner, in.EventName)
	return agent.TicketonSeatsResult{Discounts: discounts, Link: pageURL, Shown: shown}, nil
}

// sendSeatScreenshot sends a real screenshot of the (anonymous, no login
// needed) seat picker page. Unlike kino's own version of this, there is no
// gating on a mobile-originated turn: Ticketon never had a nicer Telegram
// widget to defer to, so the screenshot is the one and only presentation on
// every channel — router.SendPhoto already routes to mobile capture,
// Telegram, WhatsApp or iMessage as appropriate.
func (m *ticketonBookingManager) sendSeatScreenshot(ctx context.Context, sess *browser.Session, owner, caption string) bool {
	shot, err := sess.Screenshot(ctx)
	if err != nil || len(shot) == 0 {
		return false
	}
	if err := m.router.SendPhoto(ctx, owner, shot, caption); err != nil {
		m.a.log.Warn("ticketon seat screenshot: send", "err", err)
		return false
	}
	return true
}

// ticketonPayLinkPoll* bound how long Reserve waits for GetCheckout's
// pay_link to appear — the request that actually triggers it was never
// caught in any of the three captures seen (see
// docs/architecture/ticketon.md), so this polls the same read-only endpoint
// instead of guessing at a "confirm payment method" call.
const (
	ticketonPayLinkPollAttempts = 5
	ticketonPayLinkPollDelay    = 1500 * time.Millisecond
)

func (m *ticketonBookingManager) Reserve(ctx context.Context, owner string, in agent.TicketonReserveInput) (agent.TicketonReservation, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return agent.TicketonReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	if err := m.ensureOnSite(ctx, sess); err != nil {
		return agent.TicketonReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz page didn't load: %w", err)
	}
	loggedIn, err := m.tkt.LoggedIn(ctx, sess)
	if err != nil {
		return agent.TicketonReservation{}, err
	}
	if !loggedIn {
		// ticketon.kz has no standalone login page — the phone prompt only
		// appears once a seat is picked and "buy" is pressed on the real
		// seat-map UI (see docs/architecture/ticketon.md, п.8). Click
		// through that here so SendCode/VerifyCode have an actual login
		// form to find afterward.
		if err := m.selectSeatByVision(ctx, sess, in.Row, in.Place); err != nil {
			return agent.TicketonReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't select seat on the site: %w", err)
		}
		return agent.TicketonReservation{NeedLogin: true}, nil
	}

	plan, err := m.tkt.HallPlan(ctx, in.SessionID)
	if err != nil {
		return agent.TicketonReservation{}, err
	}
	seat, ok := plan.Seat(in.Row, in.Place)
	if !ok || !seat.Free() {
		return agent.TicketonReservation{}, errors.New("[internal note — do not quote, reply in the user's language] seat already taken or not found — refresh via ticketon_seats")
	}
	var discount *ticketon.Discount
	for _, d := range plan.DiscountsFor(seat) {
		if d.Category == in.PriceCategory {
			d := d
			discount = &d
			break
		}
	}
	if discount == nil {
		// plan.Discounts (what ticketon_seats showed earlier) covers the whole
		// hall — different sectors can sell different ticket types at
		// different prices, so a category valid elsewhere in the hall can be
		// wrong for this exact seat. DiscountsFor(seat) is the authoritative,
		// seat-specific list; naming it here lets the model re-ask with the
		// right options instead of repeating the stale hall-wide ones.
		var opts []string
		for _, d := range plan.DiscountsFor(seat) {
			opts = append(opts, fmt.Sprintf("%s (%d ₸)", d.Name, d.Price))
		}
		return agent.TicketonReservation{}, fmt.Errorf(
			"[internal note — do not quote, reply in the user's language] ticket type not available for seat row %s, place %s; available for it: %s",
			in.Row, in.Place, strings.Join(opts, ", "))
	}

	checkoutID, err := m.tkt.CreateCheckout(ctx, sess, ticketon.CheckoutRequest{
		EventID: in.EventID, HallID: in.HallID, SessionID: in.SessionID, VenueID: in.VenueID,
		Seats: []ticketon.CheckoutSeat{{
			ID: strconv.Itoa(seat.SeatSKU), PriceCategory: discount.Category, Quantity: 1,
			SectorID: strconv.Itoa(seat.SectorID), TariffID: strconv.Itoa(seat.TariffID), Type: "by_seats",
		}},
	})
	if err != nil {
		return agent.TicketonReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't reserve seat: %w", err)
	}

	var checkout ticketon.Checkout
	for attempt := 0; attempt < ticketonPayLinkPollAttempts; attempt++ {
		checkout, err = m.tkt.GetCheckout(ctx, sess, checkoutID)
		if err != nil {
			return agent.TicketonReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] reserved seat but couldn't get payment link: %w", err)
		}
		if checkout.PayLink != "" {
			break
		}
		select {
		case <-ctx.Done():
			return agent.TicketonReservation{}, ctx.Err()
		case <-time.After(ticketonPayLinkPollDelay):
		}
	}
	if checkout.PayLink == "" {
		return agent.TicketonReservation{}, errors.New("[internal note — do not quote, reply in the user's language] reserved seat but payment link hasn't appeared yet — try ticketon_reserve_seat again in a minute")
	}
	return agent.TicketonReservation{
		PayLink: checkout.PayLink, OrderID: checkout.OrderID, Amount: checkout.TotalAmount, ExpiresInMinutes: 15,
	}, nil
}

// startTicketonBookingIdleCloser mirrors startKinoBookingIdleCloser — see
// its own doc comment.
func (a *app) startTicketonBookingIdleCloser(ctx context.Context, wg *sync.WaitGroup) {
	if a.ticketonBookingMgr == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			a.ticketonBookingMgr.closeIdle()
		}
	}()
}

func (m *ticketonBookingManager) closeIdle() {
	m.mu.Lock()
	var stale []string
	now := m.a.now()
	for owner, last := range m.lastUsed {
		if now.Sub(last) > ticketonSessionIdleTimeout {
			stale = append(stale, owner)
		}
	}
	sessions := make(map[string]*browser.Session, len(stale))
	for _, owner := range stale {
		sessions[owner] = m.sessions[owner]
		delete(m.sessions, owner)
		delete(m.lastUsed, owner)
	}
	m.mu.Unlock()
	for owner, s := range sessions {
		if err := s.Close(); err != nil {
			m.a.log.Warn("ticketon booking: close idle session", "owner", owner, "err", err)
		}
	}
}
