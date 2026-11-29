package businessmode

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/i18n"
)

var ErrBookingExpired = errors.New("booking choice expired")

type BookingButton struct{ Text, Data string }
type BookingCard struct {
	Kind    string
	Text    string
	Buttons []BookingButton
}
type bookingChoice struct {
	Lang           string
	Owner          int64
	Connection     string
	Chat, User     int64
	Kind           string
	Slot           booking.Slot
	BookingID      string
	Action         string
	PriceSignature string
	Expires        time.Time
}
type bookingCompany struct {
	provider  *booking.Mock
	signature string
	day       string
}

// BookingFlow is a mock-only, company-scoped interactive booking coordinator.
// OpenBookingFlow persists appointments encrypted; cards expire on restart.
// It is intended for pilots and must not be used as a production CRM.
type BookingFlow struct {
	mu        sync.Mutex
	choices   map[string]bookingChoice
	companies map[string]bookingCompany
	now       func() time.Time
	loc       *time.Location
	path      string
	key       []byte
	ledger    map[string]bookingSnapshot
	failed    bool
}

func NewBookingFlow() *BookingFlow {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		loc = time.FixedZone("Asia/Almaty", 5*3600)
	}
	return &BookingFlow{choices: map[string]bookingChoice{}, companies: map[string]bookingCompany{}, now: time.Now, loc: loc, ledger: map[string]bookingSnapshot{}}
}

// DeleteCompany clears the mock's appointments and any outstanding cards.
// The caller must first verify the owner against the company's profile.
func (f *BookingFlow) DeleteCompany(connection string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.companies, connection)
	delete(f.ledger, connection)
	for id, c := range f.choices {
		if c.Connection == connection {
			delete(f.choices, id)
		}
	}
	if err := f.save(); err != nil {
		f.failed = true
		return err
	}
	return nil
}
func bookingSignature(p Profile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|", p.Schedule)
	for i, s := range p.Services {
		fmt.Fprintf(&b, "%d:%s:%d|", i, s.ID, s.DurationMinutes)
	}
	for i, s := range p.Staff {
		fmt.Fprintf(&b, "%d:%s|", i, s.ID)
	}
	return b.String()
}
func bookingPrices(p Profile) string {
	var b strings.Builder
	for _, s := range p.Services {
		fmt.Fprintf(&b, "%q:%q:%q|", s.ID, s.Name, s.Price)
	}
	return b.String()
}

var dailyHours = regexp.MustCompile(`(?i)^\s*(?:ежедневно|каждый день|күн сайын|daily)\s+(\d{1,2}):(\d{2})\s*[-–—]\s*(\d{1,2}):(\d{2})\s*$`)

func parseDaily(s string) (int, int, bool) {
	m := dailyHours.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	d, _ := strconv.Atoi(m[4])
	start, end := a*60+b, c*60+d
	return start, end, a < 24 && c < 24 && b < 60 && d < 60 && start < end
}
func (f *BookingFlow) company(p Profile) (*booking.Mock, error) {
	if f.failed {
		return nil, errors.New("mock booking storage unavailable")
	}
	if p.Disabled || p.Provider != "" && p.Provider != "mock" {
		return nil, errors.New("mock provider unavailable")
	}
	sig := bookingSignature(p)
	day := f.now().In(f.loc).Format("2006-01-02")
	if current, ok := f.companies[p.ConnectionID]; ok {
		if current.signature != sig {
			return nil, errors.New("company schedule or services changed; restart required")
		}
		if current.day == day {
			return current.provider, nil
		}
		// Rebuilding changes the mock's internal appointment IDs. Expire every
		// card for this company before accepting another tap.
		delete(f.companies, p.ConnectionID)
		for id, choice := range f.choices {
			if choice.Connection == p.ConnectionID {
				delete(f.choices, id)
			}
		}
	}
	snapshot, hasSnapshot := f.ledger[p.ConnectionID]
	if hasSnapshot && len(snapshot.Appointments) > 0 && snapshot.Signature != sig {
		return nil, errors.New("schedule or staff changed with existing bookings")
	}
	start, end, ok := parseDaily(p.Schedule)
	if !ok {
		return nil, errors.New("schedule must be ежедневнo HH:MM-HH:MM")
	}
	if len(p.Services) == 0 || len(p.Staff) == 0 {
		return nil, errors.New("services and staff required")
	}
	var services []booking.Service
	var staff []booking.Staff
	var slots []booking.Slot
	for i, s := range p.Services {
		if strings.TrimSpace(s.Name) == "" || s.DurationMinutes <= 0 || s.DurationMinutes > 1440 {
			continue
		}
		id := s.ID
		if id == "" {
			id = fmt.Sprintf("service-%d", i)
		}
		services = append(services, booking.Service{ID: id, Name: s.Name, Duration: time.Duration(s.DurationMinutes) * time.Minute})
	}
	for i, s := range p.Staff {
		if strings.TrimSpace(s.Name) == "" {
			continue
		}
		id := s.ID
		if id == "" {
			id = fmt.Sprintf("staff-%d", i)
		}
		staff = append(staff, booking.Staff{ID: id, Name: s.Name})
	}
	now := f.now().In(f.loc)
	date := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, f.loc)
	for day := 0; day < 14; day++ {
		for _, svc := range services {
			for _, st := range staff {
				for minute := start; minute+int(svc.Duration/time.Minute) <= end; minute += 30 {
					t := date.AddDate(0, 0, day).Add(time.Duration(minute) * time.Minute)
					if t.After(now) {
						slots = append(slots, booking.Slot{ServiceID: svc.ID, StaffID: st.ID, Start: t})
					}
				}
			}
		}
	}
	if len(services) == 0 || len(staff) == 0 {
		return nil, errors.New("services and staff required")
	}
	for _, a := range snapshot.Appointments {
		if a.Slot.Start.After(now) {
			slots = append(slots, a.Slot)
		}
	}
	provider := booking.NewMock(services, staff, slots)
	for i, a := range snapshot.Appointments {
		if !a.Slot.Start.After(now) {
			continue
		}
		restored, err := provider.Book(context.Background(), a.Slot, a.Client)
		if err != nil {
			return nil, errors.New("cannot restore mock booking")
		}
		snapshot.Appointments[i] = restored
	}
	snapshot.Signature = sig
	f.ledger[p.ConnectionID] = snapshot
	f.companies[p.ConnectionID] = bookingCompany{provider, sig, day}
	return provider, nil
}
func (f *BookingFlow) choice(c bookingChoice) (string, error) {
	for id, existing := range f.choices {
		if !f.now().Before(existing.Expires) {
			delete(f.choices, id)
		}
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := base64.RawURLEncoding.EncodeToString(b)
	c.Expires = f.now().Add(30 * time.Minute)
	f.choices[id] = c
	return "bm:" + id, nil
}
func identity(p Profile, chat, user int64) error {
	if p.OwnerID == 0 || p.ConnectionID == "" || p.Disabled || chat == 0 || user == 0 || chat != user {
		return errors.New("invalid business conversation")
	}
	return nil
}
func (f *BookingFlow) Start(ctx context.Context, p Profile, chat, user int64, langs ...string) (BookingCard, error) {
	if err := identity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	if !p.Permission.Allows("book") {
		return BookingCard{}, booking.ErrForbidden
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	provider, err := f.company(p)
	if err != nil {
		return BookingCard{}, err
	}
	services, err := provider.Services(ctx)
	if err != nil {
		return BookingCard{}, err
	}
	card := BookingCard{Text: i18n.T(flowLang(langs), "business_flow.booking_service")}
	for _, service := range services {
		data, err := f.choice(bookingChoice{Lang: flowLang(langs), Owner: p.OwnerID, Connection: p.ConnectionID, Chat: chat, User: user, Kind: "service", Slot: booking.Slot{ServiceID: service.ID}})
		if err != nil {
			return BookingCard{}, err
		}
		card.Buttons = append(card.Buttons, BookingButton{Text: service.Name, Data: data})
		if len(card.Buttons) == 8 {
			break
		}
	}
	return card, nil
}

// Manage offers only appointments belonging to the Telegram user.
func (f *BookingFlow) Manage(ctx context.Context, p Profile, chat, user int64, action string, langs ...string) (BookingCard, error) {
	if err := identity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	if (action != "cancel" && action != "reschedule") || !p.Permission.Allows(action) {
		return BookingCard{}, booking.ErrForbidden
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	provider, err := f.company(p)
	if err != nil {
		return BookingCard{}, err
	}
	appointments, err := provider.FindClientBookings(ctx, booking.Client{TelegramID: user})
	if err != nil {
		return BookingCard{}, err
	}
	card := BookingCard{Text: i18n.T(flowLang(langs), "business_flow.booking_mine")}
	for _, a := range appointments {
		if !a.Slot.Start.After(f.now()) {
			continue
		}
		data, err := f.choice(bookingChoice{Lang: flowLang(langs), Owner: p.OwnerID, Connection: p.ConnectionID, Chat: chat, User: user, Kind: "manage", Slot: a.Slot, BookingID: a.ID, Action: action})
		if err != nil {
			return BookingCard{}, err
		}
		card.Buttons = append(card.Buttons, BookingButton{Text: a.Slot.Start.In(f.loc).Format("02.01.2006 15:04"), Data: data})
		if len(card.Buttons) == 8 {
			break
		}
	}
	if len(card.Buttons) == 0 {
		card.Text = i18n.T(flowLang(langs), "business_flow.booking_none")
	}
	return card, nil
}

// Tap consumes an opaque choice once. The caller must pass the freshly loaded
// company profile and the actual Telegram business connection, chat and user.
func (f *BookingFlow) Tap(ctx context.Context, p Profile, connection string, chat, user int64, data string, langs ...string) (BookingCard, error) {
	if err := identity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	if connection != p.ConnectionID {
		return BookingCard{}, booking.ErrForbidden
	}
	id, ok := strings.CutPrefix(data, "bm:")
	if !ok {
		return BookingCard{}, ErrBookingExpired
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// Refresh the daily horizon before resolving a card: rebuilding invalidates
	// cards with old internal appointment IDs, including a card tapped at midnight.
	provider, err := f.company(p)
	if err != nil {
		return BookingCard{}, err
	}
	c, ok := f.choices[id]
	if !ok || c.Owner != p.OwnerID || c.Connection != connection || c.Chat != chat || c.User != user || !f.now().Before(c.Expires) {
		return BookingCard{}, ErrBookingExpired
	}
	delete(f.choices, id)
	lang := c.Lang
	if len(langs) > 0 && langs[0] != "" {
		lang = langs[0]
	}
	action := c.Action
	if action == "" {
		action = "book"
	}
	if !p.Permission.Allows(action) {
		return BookingCard{}, booking.ErrForbidden
	}
	if c.BookingID != "" {
		current := false
		for _, a := range f.ledger[p.ConnectionID].Appointments {
			if a.ID == c.BookingID && a.Slot.Start.After(f.now()) {
				current = true
				break
			}
		}
		if !current {
			return BookingCard{}, ErrBookingExpired
		}
	}
	switch c.Kind {
	case "manage":
		if c.Action == "cancel" {
			c.Kind = "confirm_cancel"
			data, err := f.choice(c)
			if err != nil {
				return BookingCard{}, err
			}
			return BookingCard{Text: i18n.T(lang, "business_flow.booking_cancel_confirm", bookingTime(c.Slot.Start.In(f.loc), lang)), Buttons: []BookingButton{{Text: i18n.T(lang, "business_flow.booking_cancel_button"), Data: data}}}, nil
		}
		c.Kind = "service"
		c.Action = "reschedule"
		fallthrough
	case "service":
		slots, err := provider.Slots(ctx, c.Slot.ServiceID, "", f.now(), f.now().Add(14*24*time.Hour))
		if err != nil {
			return BookingCard{}, err
		}
		card := BookingCard{Text: i18n.T(lang, "business_flow.booking_slots")}
		staff, _ := provider.Staff(ctx)
		names := map[string]string{}
		for _, s := range staff {
			names[s.ID] = s.Name
		}
		for _, slot := range slots {
			next := c
			next.Kind = "slot"
			next.Slot = slot
			data, err := f.choice(next)
			if err != nil {
				return BookingCard{}, err
			}
			card.Buttons = append(card.Buttons, BookingButton{Text: slot.Start.In(f.loc).Format("02.01 15:04") + " · " + names[slot.StaffID], Data: data})
			if len(card.Buttons) == 8 {
				break
			}
		}
		if len(card.Buttons) == 0 {
			card.Text = i18n.T(lang, "business_flow.booking_no_slots")
		}
		return card, nil
	case "slot":
		c.PriceSignature = bookingPrices(p)
		c.Kind = "confirm"
		if c.Action == "reschedule" {
			c.Kind = "confirm_reschedule"
		}
		next, err := f.choice(c)
		if err != nil {
			return BookingCard{}, err
		}
		var details []string
		for i, s := range p.Services {
			if s.ID == c.Slot.ServiceID || (s.ID == "" && fmt.Sprintf("service-%d", i) == c.Slot.ServiceID) {
				details = append(details, s.Name, s.Price)
				break
			}
		}
		for i, s := range p.Staff {
			if s.ID == c.Slot.StaffID || (s.ID == "" && fmt.Sprintf("staff-%d", i) == c.Slot.StaffID) {
				details = append(details, s.Name)
				break
			}
		}
		return BookingCard{Text: i18n.T(lang, "business_flow.booking_confirm", strings.Join(details, " · "), bookingTime(c.Slot.Start.In(f.loc), lang)), Buttons: []BookingButton{{Text: i18n.T(lang, "business_flow.booking_confirm_button"), Data: next}}}, nil
	case "confirm":
		if c.PriceSignature != bookingPrices(p) {
			return BookingCard{}, ErrBookingExpired
		}
		if !c.Slot.Start.After(f.now()) {
			return BookingCard{}, booking.ErrUnavailable
		}
		a, err := provider.Book(ctx, c.Slot, booking.Client{TelegramID: user})
		if err != nil {
			return BookingCard{}, err
		}
		snapshot := f.ledger[p.ConnectionID]
		snapshot.Appointments = append(snapshot.Appointments, a)
		f.ledger[p.ConnectionID] = snapshot
		if err := f.save(); err != nil {
			f.failed = true
			return BookingCard{}, err
		}
		return BookingCard{Kind: "book", Text: i18n.T(lang, "business_flow.booking_done", bookingTime(c.Slot.Start.In(f.loc), lang))}, nil
	case "confirm_cancel":
		if err := provider.Cancel(ctx, c.BookingID, booking.Client{TelegramID: user}); err != nil {
			return BookingCard{}, err
		}
		snapshot := f.ledger[p.ConnectionID]
		for i, a := range snapshot.Appointments {
			if a.ID == c.BookingID {
				snapshot.Appointments = append(snapshot.Appointments[:i], snapshot.Appointments[i+1:]...)
				break
			}
		}
		f.ledger[p.ConnectionID] = snapshot
		if err := f.save(); err != nil {
			f.failed = true
			return BookingCard{}, err
		}
		return BookingCard{Kind: "cancel", Text: i18n.T(lang, "business_flow.booking_cancelled")}, nil
	case "confirm_reschedule":
		if c.PriceSignature != bookingPrices(p) {
			return BookingCard{}, ErrBookingExpired
		}
		if !c.Slot.Start.After(f.now()) {
			return BookingCard{}, booking.ErrUnavailable
		}
		a, err := provider.Reschedule(ctx, c.BookingID, booking.Client{TelegramID: user}, c.Slot)
		if err != nil {
			return BookingCard{}, err
		}
		snapshot := f.ledger[p.ConnectionID]
		for i, old := range snapshot.Appointments {
			if old.ID == c.BookingID {
				snapshot.Appointments[i] = a
				break
			}
		}
		f.ledger[p.ConnectionID] = snapshot
		if err := f.save(); err != nil {
			f.failed = true
			return BookingCard{}, err
		}
		return BookingCard{Kind: "reschedule", Text: i18n.T(lang, "business_flow.booking_rescheduled", bookingTime(c.Slot.Start.In(f.loc), lang))}, nil
	default:
		return BookingCard{}, ErrBookingExpired
	}
}
