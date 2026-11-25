package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mobileapi"
)

// kinoSessionIdleTimeout closes a person's kino.kz Chrome profile after this
// long unused, same idea as browser.Manager's own idle pruning but simpler —
// there's no job/outcome protocol here, just a cached logged-in session.
const kinoSessionIdleTimeout = 20 * time.Minute

// kinoBookingManager implements agent.KinoBooking. It keeps one dedicated,
// persistent browser.Session per owner — profile key "kino:"+owner, separate
// from web_task's own profile for the same person (see internal/app/platonus.go
// for the identical reasoning) — and drives internal/kino's authenticated
// calls through it. kino.kz has no password at all, so there is nothing to
// store here: the person logs in live, once in a while, through the same
// one-time live-view link mechanism web_task already uses for CAPTCHA/SMS
// handoff (see browser_web.go, cloudbrowser.go).
type kinoBookingManager struct {
	a    *app
	kino *kino.Client
	// router is set once serve() builds the real one (see serve.go), mirroring
	// a.mobile.router's deferred wiring — Seats needs it to send the seat-map
	// widget (see kino_seatmap.go) but is constructed in setup(), before any
	// router exists.
	router router

	mu       sync.Mutex
	sessions map[string]*browser.Session
	lastUsed map[string]time.Time
}

func newKinoBookingManager(a *app) *kinoBookingManager {
	return &kinoBookingManager{a: a, kino: kino.New(), sessions: map[string]*browser.Session{}, lastUsed: map[string]time.Time{}}
}

func (m *kinoBookingManager) session(ctx context.Context, owner string) (*browser.Session, error) {
	m.mu.Lock()
	if s, ok := m.sessions[owner]; ok {
		m.lastUsed[owner] = m.a.now()
		m.mu.Unlock()
		return s, nil
	}
	m.mu.Unlock()

	s, err := browser.Start(ctx, m.a.cfg.BrowserBin, m.a.cfg.DataDir, "kino:"+owner, m.a.cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.sessions[owner] = s
	m.lastUsed[owner] = m.a.now()
	m.mu.Unlock()
	return s, nil
}

// ticketURL is the same ticket-purchase page kino_sessions' own buy_url
// points at — opening it while logged out is exactly what makes kino.kz
// redirect to /ru/login (see internal/kino's doc comment on that
// behavior), so navigating here first does double duty: it's the page a
// logged-in session can read the hall plan from, and it's what makes the
// live view show a real login page instead of a blank about:blank tab.
func (m *kinoBookingManager) ticketURL(movieID, seanceID, cinemaID, cityID int) string {
	return fmt.Sprintf("%s/ru/movie/%d/tickets/%d?cinemaId=%d&cityId=%d", m.kino.BaseURL, movieID, seanceID, cinemaID, cityID)
}

// ensureTicketsPage navigates sess to the ticket page only if it isn't
// already somewhere on kino.kz — a fresh session starts on about:blank and
// needs this, but re-navigating a session that's mid-login (e.g. the person
// is typing their SMS code right now) would just disrupt them.
func (m *kinoBookingManager) ensureTicketsPage(ctx context.Context, sess *browser.Session, movieID, seanceID, cinemaID, cityID int) error {
	if current, err := sess.URL(ctx); err == nil && strings.Contains(current, "kino.kz") {
		return nil
	}
	return sess.Navigate(ctx, m.ticketURL(movieID, seanceID, cinemaID, cityID))
}

// errSalesClosed means kino.kz itself has closed sales for this showtime —
// true regardless of login, so checkSalesClosed runs before any auth check
// and short-circuits straight to a chat answer instead of a login link that
// would only lead the person to a dead live-view page.
var errSalesClosed = errors.New("[internal note — do not quote, reply in the user's language] the cinema closed ticket sales for this showtime — suggest viewing at a different time or cinema via kino_sessions")

// checkSalesClosed reads the ticket page's own visible text for kino.kz's
// "sales closed" banner. A VisibleText error is swallowed (best-effort) so
// the normal HallPlan/login-link flow still runs and surfaces whatever the
// real problem turns out to be.
func (m *kinoBookingManager) checkSalesClosed(ctx context.Context, sess *browser.Session) error {
	text, err := sess.VisibleText(ctx)
	if err != nil {
		return nil
	}
	if kino.SalesClosed(text) {
		return errSalesClosed
	}
	return nil
}

// sendSeatScreenshot sends a real screenshot of the live, already-logged-in
// kino.kz ticket page — the mobile app's current stand-in for a proper
// seat-map card (see the commented-out sendKinoSeatmapMobile call in Seats).
// ok=false (no error) means it isn't applicable (not a mobile-originated
// turn) or the screenshot/send failed; either way the caller falls back to
// the plain text seat list.
func (m *kinoBookingManager) sendSeatScreenshot(ctx context.Context, sess *browser.Session, owner, caption string) bool {
	if _, ok := mobileapi.CaptureFrom(ctx); !ok {
		return false
	}
	shot, err := sess.Screenshot(ctx)
	if err != nil || len(shot) == 0 {
		return false
	}
	if err := m.router.SendPhoto(ctx, owner, shot, caption); err != nil {
		m.a.log.Warn("kino seat screenshot: send", "err", err)
		return false
	}
	return true
}

// loginLink issues a one-time live-view link pointed at owner's kino session,
// reusing web_task's existing plumbing (see browser_web.go's generalized
// liveView.Resolve) rather than building a second one.
func (m *kinoBookingManager) loginLink(owner string) (string, error) {
	if m.a.browserLinks == nil {
		return "", errors.New("[internal note — do not quote, reply in the user's language] live browser view is not configured (needs the same OPENAI_API_KEY/ZIZ_PUBLIC_URL/ZIZ_SECRET_KEY as web_task)")
	}
	sessionKey := "kino:" + owner
	token, err := m.a.browserLinks.Issue(sessionKey)
	if err != nil {
		return "", err
	}
	resolve := func() (*browser.Session, bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		s, ok := m.sessions[owner]
		if ok {
			m.lastUsed[owner] = m.a.now()
		}
		return s, ok
	}
	view := liveView{SessionID: sessionKey, Resolve: resolve, Expires: m.a.now().Add(15 * time.Minute)}
	m.a.liveMu.Lock()
	m.a.liveBySession[sessionKey] = view
	m.a.liveMu.Unlock()
	return m.a.web.URL("/s/" + token), nil
}

func (m *kinoBookingManager) Seats(ctx context.Context, owner string, in agent.KinoSeatsInput) (agent.KinoSeatsResult, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return agent.KinoSeatsResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	if err := m.ensureTicketsPage(ctx, sess, in.MovieID, in.SeanceID, in.CinemaID, in.CityID); err != nil {
		return agent.KinoSeatsResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] kino.kz page didn't open: %w", err)
	}
	if err := m.checkSalesClosed(ctx, sess); err != nil {
		return agent.KinoSeatsResult{}, err
	}
	plan, err := m.kino.HallPlan(ctx, sess, in.CityID, in.SeanceID, "")
	if errors.Is(err, kino.ErrNotLoggedIn) {
		link, lerr := m.loginLink(owner)
		if lerr != nil {
			return agent.KinoSeatsResult{}, lerr
		}
		return agent.KinoSeatsResult{LoginLink: link}, nil
	}
	if err != nil {
		return agent.KinoSeatsResult{}, err
	}
	title := plan.TheatreName
	if plan.HallName != "" {
		title += ", " + plan.HallName
	}
	ctxInfo := kinoSeatmapContext{
		Owner: owner, MovieID: in.MovieID, MovieName: in.MovieName, AgeRestriction: in.AgeRestriction,
		CinemaID: in.CinemaID, SeanceID: in.SeanceID, CityID: in.CityID, Plan: plan,
	}
	// The hall's whole ticket-type catalog, independent of any one seat — a
	// screenshot (or widget) leaves the model with no per-seat Seats/Discounts
	// of its own, but it still needs a discount_id once the person names a
	// seat and ticket type in plain text, see KinoSeatsResult.Discounts.
	hallDiscounts := make([]agent.KinoDiscount, len(plan.Discounts))
	for i, d := range plan.Discounts {
		hallDiscounts[i] = agent.KinoDiscount{ID: d.DiscountID, Name: d.Name, Price: d.Price}
	}
	if shown, werr := m.a.sendKinoSeatmap(ctx, title, owner, plan, ctxInfo); werr != nil {
		m.a.log.Warn("kino seatmap: falling back to plain list", "err", werr)
	} else if shown {
		return agent.KinoSeatsResult{Shown: true, Discounts: hallDiscounts}, nil
	}
	// The hand-built mobile seat-map card (every seat laid out in its own
	// illustrated grid) kept shipping with rough edges the real kino.kz page
	// never has — wrong row order, unclear colors, no way to act on a tap
	// beyond re-sending plain text that just reopens the same card. Disabled
	// in favor of a real screenshot of the live, already-logged-in kino.kz
	// page below; see sendKinoSeatmapMobile/buildSeatmapRows to revive it.
	// if m.a.sendKinoSeatmapMobile(ctx, title, owner, plan) {
	// 	return agent.KinoSeatsResult{Shown: true}, nil
	// }
	if m.sendSeatScreenshot(ctx, sess, owner, title) {
		return agent.KinoSeatsResult{Shown: true, Discounts: hallDiscounts}, nil
	}
	result := agent.KinoSeatsResult{HallName: plan.HallName, TheatreName: plan.TheatreName}
	for _, seat := range bestFreeSeats(plan, 6) {
		var discounts []agent.KinoDiscount
		for _, d := range plan.DiscountsFor(seat) {
			discounts = append(discounts, agent.KinoDiscount{ID: d.DiscountID, Name: d.Name, Price: d.Price})
		}
		result.Seats = append(result.Seats, agent.KinoSeat{Row: seat.Row, Place: seat.Place, Discounts: discounts})
	}
	return result, nil
}

// bestFreeSeats picks up to n free seats closest to the hall's geometric
// center (x/y the API itself gives per seat) — a reasonable "good seats"
// default absent any stated preference from the person.
func bestFreeSeats(plan kino.HallPlan, n int) []kino.Seat {
	if len(plan.Seats) == 0 {
		return nil
	}
	var sumX, sumY int
	for _, s := range plan.Seats {
		sumX += s.X
		sumY += s.Y
	}
	cx := float64(sumX) / float64(len(plan.Seats))
	cy := float64(sumY) / float64(len(plan.Seats))

	free := make([]kino.Seat, 0, len(plan.Seats))
	for _, s := range plan.Seats {
		if s.Free() {
			free = append(free, s)
		}
	}
	sort.Slice(free, func(i, j int) bool {
		dxi, dyi := float64(free[i].X)-cx, float64(free[i].Y)-cy
		dxj, dyj := float64(free[j].X)-cx, float64(free[j].Y)-cy
		return dxi*dxi+dyi*dyi < dxj*dxj+dyj*dyj
	})
	if len(free) > n {
		free = free[:n]
	}
	return free
}

func (m *kinoBookingManager) Reserve(ctx context.Context, owner string, in agent.KinoReserveInput) (agent.KinoReservation, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return agent.KinoReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	if err := m.ensureTicketsPage(ctx, sess, in.MovieID, in.SeanceID, in.CinemaID, in.CityID); err != nil {
		return agent.KinoReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] kino.kz page didn't open: %w", err)
	}
	if err := m.checkSalesClosed(ctx, sess); err != nil {
		return agent.KinoReservation{}, err
	}
	plan, err := m.kino.HallPlan(ctx, sess, in.CityID, in.SeanceID, "")
	if errors.Is(err, kino.ErrNotLoggedIn) {
		link, lerr := m.loginLink(owner)
		if lerr != nil {
			return agent.KinoReservation{}, lerr
		}
		return agent.KinoReservation{LoginLink: link}, nil
	}
	if err != nil {
		return agent.KinoReservation{}, err
	}
	seat, ok := plan.Seat(in.Row, in.Place)
	if !ok || !seat.Free() {
		return agent.KinoReservation{}, errors.New("[internal note — do not quote, reply in the user's language] this seat is taken or not found — refresh via movie_seats")
	}
	var discount *kino.Discount
	for _, d := range plan.DiscountsFor(seat) {
		if d.DiscountID == in.DiscountID {
			d := d
			discount = &d
			break
		}
	}
	if discount == nil {
		return agent.KinoReservation{}, errors.New("[internal note — do not quote, reply in the user's language] this ticket type is not available for this seat — choose from discount_id returned by movie_seats")
	}

	reserved, err := m.kino.Reserve(ctx, sess, kino.ReserveRequest{
		Amount: discount.Price, CinemaID: in.CinemaID, SeanceID: in.SeanceID,
		Seats: []kino.ReserveSeat{{
			DiscountID: discount.DiscountID, DiscountName: discount.Name,
			Place: seat.Place, PlaceID: seat.ID, PlaceTypeID: seat.PlaceTypeID,
			Price: discount.Price, PriceIndex: 0, Row: seat.Row,
		}},
	})
	if err != nil {
		return agent.KinoReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't reserve the seat: %w", err)
	}

	seanceAt := time.Now().UTC()
	if parsed, perr := time.ParseInLocation(kino.SeanceDateLayout, plan.SeanceAt, m.a.cfg.Location); perr == nil {
		seanceAt = parsed.UTC()
	}
	rowN, _ := strconv.Atoi(seat.Row)
	placeN, _ := strconv.Atoi(seat.Place)
	invoice, err := m.kino.CreateInvoice(ctx, sess, kino.CreateInvoiceRequest{
		Date: seanceAt, ReservationID: reserved.ReservationID, ReservationNumber: reserved.ReservationNumber,
		Platform: "web_mobile", EntryPoint: "kino.kz", Amount: discount.Price, SessionID: strconv.Itoa(in.SeanceID),
		Tickets: []kino.InvoiceTicket{{
			AgeRestriction: in.AgeRestriction, Hall: plan.TheatreID, HallName: plan.HallName, Level: 1,
			MovieFormat: "PRESALE", MovieName: in.MovieName, Place: placeN, Row: rowN, Theatre: plan.TheatreName,
		}},
		Version: "v1.0",
	})
	if err != nil {
		// The reservation itself (not yet an invoice) has no cancel endpoint
		// we know of — it releases itself after kino.kz's own 5-minute hold.
		return agent.KinoReservation{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] reserved the seat but couldn't create an order — reservation will be released in 5 minutes: %w", err)
	}
	checkoutURL := m.kino.CheckoutURL(in.MovieID, in.SeanceID, invoice.ID, in.CinemaID, in.CityID)
	// That checkout page is kino.kz's own first-party page — it needs the
	// same logged-in session Ziz's browser has, which the person's own phone
	// browser never shares (they only ever logged in inside Ziz's live view),
	// so handing it over as-is just shows kino.kz's own error page. Kazakh
	// ticket sites hand off to a standalone payment gateway (Kaspi/Epay/
	// Homebank/…) for the actual payment, and those are public — if the
	// already-logged-in session lands on one, prefer that link instead; same
	// detection web_task already uses for its own payment handoff (see
	// browser.PaymentRisk). Best effort: if navigation fails or the checkout
	// page needs a click before it gets there, this silently falls back to
	// the plain checkout link, same as before.
	if err := sess.Navigate(ctx, checkoutURL); err == nil {
		if risk, rerr := sess.PaymentRisk(ctx); rerr == nil && risk.PaymentURL != "" {
			checkoutURL = risk.PaymentURL
		}
		// There is no way for the person to check what the authenticated
		// session itself sees at checkoutURL — the live view has no address
		// bar, only clicks/typing on whatever is already open — so send it
		// as a screenshot alongside the link. Doubles as the one diagnostic
		// that actually distinguishes "needs a session the phone doesn't
		// have" (this screenshot shows a normal order) from "the checkout
		// request itself is wrong" (this screenshot errors too, logged in
		// and all) without needing a second round trip to find out.
		orderTitle := "Заказ: " + plan.TheatreName
		if plan.HallName != "" {
			orderTitle += ", " + plan.HallName
		}
		m.sendSeatScreenshot(ctx, sess, owner, orderTitle)
	}
	return agent.KinoReservation{
		CheckoutURL:      checkoutURL,
		Amount:           invoice.Amount,
		ExpiresInMinutes: 5,
		InvoiceID:        invoice.ID,
		ReservationID:    reserved.ReservationID,
	}, nil
}

func (m *kinoBookingManager) Cancel(ctx context.Context, owner string, invoiceID int, reservationID string, seanceID int) error {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	return m.kino.CancelInvoice(ctx, sess, invoiceID, reservationID, seanceID)
}

// startKinoBookingIdleCloser is its own small goroutine (like startPlatonus)
// instead of enlarging serve.go — closes Chrome profiles nobody's used in a
// while so they don't pile up as background processes.
func (a *app) startKinoBookingIdleCloser(ctx context.Context, wg *sync.WaitGroup) {
	if a.kinoBookingMgr == nil {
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
			a.kinoBookingMgr.closeIdle()
		}
	}()
}

func (m *kinoBookingManager) closeIdle() {
	m.mu.Lock()
	var stale []string
	now := m.a.now()
	for owner, last := range m.lastUsed {
		if now.Sub(last) > kinoSessionIdleTimeout {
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
			m.a.log.Warn("kino booking: close idle session", "owner", owner, "err", err)
		}
	}
}
