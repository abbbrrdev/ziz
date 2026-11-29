package businessmode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/i18n"
)

type AltegioFactory func(Profile) (booking.BookingProvider, error)
type AltegioFlow struct {
	mu       sync.Mutex
	choices  map[string]altegioChoice
	waiting  map[string]altegioChoice
	factory  AltegioFactory
	now      func() time.Time
	loc      *time.Location
	markers  map[string]string
	path     string
	keyBytes []byte
}
type altegioChoice struct {
	owner                   int64
	connection              string
	chat, user              int64
	kind, action, bookingID string
	slot                    booking.Slot
	service                 booking.Service
	name, phone, staffName  string
	lang                    string
	expires                 time.Time
	profileHash             [32]byte
}

func NewAltegioFlow(factory AltegioFactory, loc *time.Location) *AltegioFlow {
	return &AltegioFlow{choices: map[string]altegioChoice{}, waiting: map[string]altegioChoice{}, markers: map[string]string{}, factory: factory, now: time.Now, loc: loc}
}

// OpenAltegioFlow persists only the fact that a phone was requested. After a
// restart the first customer message is consumed safely; stale cards are not restored.
func OpenAltegioFlow(dir string, key []byte, factory AltegioFactory, loc *time.Location) (*AltegioFlow, error) {
	if err := crypt.RequireKey(key, "altegio_phone_pending.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f := NewAltegioFlow(factory, loc)
	f.path = filepath.Join(dir, "altegio_phone_pending.json")
	f.keyBytes = append([]byte(nil), key...)
	if err := crypt.LoadJSON(f.path, f.keyBytes, "altegio-phone-pending", &f.markers); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if f.markers == nil {
		f.markers = map[string]string{}
	}
	return f, nil
}
func (f *AltegioFlow) saveMarkers() error {
	if f.path == "" {
		return nil
	}
	return crypt.SaveJSON(f.path, f.keyBytes, "altegio-phone-pending", f.markers)
}
func altegioIdentity(p Profile, chat, user int64) error {
	if err := identity(p, chat, user); err != nil {
		return err
	}
	if p.Provider != "altegio" || p.AltegioCompanyID == "" || p.AltegioToken == "" {
		return booking.ErrForbidden
	}
	return nil
}
func altegioProfileHash(p Profile) [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s\x00%t", p.OwnerID, p.ConnectionID, p.AltegioCompanyID, p.AltegioToken, p.Permission, p.Disabled)))
}
func (f *AltegioFlow) key(p Profile, chat, user int64) string {
	return fmt.Sprintf("%s:%d:%d", p.ConnectionID, chat, user)
}
func (f *AltegioFlow) add(c altegioChoice) (string, error) {
	var id [18]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	key := base64.RawURLEncoding.EncodeToString(id[:])
	c.expires = f.now().Add(15 * time.Minute)
	f.choices[key] = c
	return "ba:" + key, nil
}
func (f *AltegioFlow) startChoice(p Profile, chat, user int64, kind string) altegioChoice {
	return altegioChoice{owner: p.OwnerID, connection: p.ConnectionID, chat: chat, user: user, kind: kind, profileHash: altegioProfileHash(p)}
}
func (f *AltegioFlow) Start(ctx context.Context, p Profile, chat, user int64, action string, langs ...string) (BookingCard, error) {
	if f == nil || f.factory == nil || f.loc == nil {
		return BookingCard{}, booking.ErrInvalid
	}
	if err := altegioIdentity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	if !p.Permission.Allows(action) {
		return BookingCard{}, booking.ErrForbidden
	}
	if action != "book" && action != "cancel" && action != "reschedule" {
		return BookingCard{}, booking.ErrInvalid
	}
	provider, err := f.factory(p)
	if err != nil {
		return BookingCard{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.startChoice(p, chat, user, "service")
	c.action = action
	c.lang = flowLang(langs)
	if action != "book" {
		appointments, e := provider.FindClientBookings(ctx, booking.Client{TelegramID: user})
		if e != nil {
			return BookingCard{}, e
		}
		card := BookingCard{Text: i18n.T(c.lang, "business_flow.booking_mine")}
		for _, a := range appointments {
			if !a.Slot.Start.After(f.now()) {
				continue
			}
			next := c
			next.kind = "manage"
			next.bookingID = a.ID
			next.slot = a.Slot
			data, e := f.add(next)
			if e != nil {
				return BookingCard{}, e
			}
			card.Buttons = append(card.Buttons, BookingButton{Text: a.Slot.Start.In(f.loc).Format("02.01.2006 15:04"), Data: data})
			if len(card.Buttons) == 8 {
				break
			}
		}
		if len(card.Buttons) == 0 {
			card.Text = i18n.T(c.lang, "business_flow.booking_none")
		}
		return card, nil
	}
	services, err := provider.Services(ctx)
	if err != nil {
		return BookingCard{}, err
	}
	card := BookingCard{Text: i18n.T(c.lang, "business_flow.booking_service")}
	for _, v := range services {
		next := c
		next.service = v
		data, e := f.add(next)
		if e != nil {
			return BookingCard{}, e
		}
		card.Buttons = append(card.Buttons, BookingButton{Text: v.Name, Data: data})
		if len(card.Buttons) == 8 {
			break
		}
	}
	return card, nil
}

// WaitingPhone is true only for an authenticated customer and their own chat.
// Intercept this message before history/model; never log or persist it in chat.
func (f *AltegioFlow) WaitingPhone(p Profile, chat, user int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.markers[f.key(p, chat, user)]
	return ok
}
func validAltegioPhone(text string) bool {
	digits := 0
	for _, r := range text {
		if r >= '0' && r <= '9' {
			digits++
		} else if r != '+' && r != ' ' && r != '-' && r != '(' && r != ')' {
			return false
		}
	}
	return digits >= 7 && digits <= 15
}
func (f *AltegioFlow) Phone(p Profile, chat, user int64, text, name string) (BookingCard, error) {
	if err := altegioIdentity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := f.key(p, chat, user)
	c, ok := f.waiting[key]
	if !ok || !f.now().Before(c.expires) || c.profileHash != altegioProfileHash(p) || !p.Permission.Allows("book") {
		delete(f.markers, key)
		if err := f.saveMarkers(); err != nil {
			return BookingCard{}, err
		}
		return BookingCard{}, ErrBookingExpired
	}
	if !validAltegioPhone(text) || strings.TrimSpace(name) == "" || len([]rune(name)) > 100 {
		return BookingCard{Text: i18n.T(c.lang, "business_flow.altegio_phone_invalid")}, nil
	}
	delete(f.waiting, key)
	delete(f.markers, key)
	if err := f.saveMarkers(); err != nil {
		return BookingCard{}, err
	}
	c.phone = strings.TrimSpace(text)
	c.name = strings.TrimSpace(name)
	c.kind = "confirm_book"
	data, err := f.add(c)
	if err != nil {
		return BookingCard{}, err
	}
	return BookingCard{Text: i18n.T(c.lang, "business_flow.booking_confirm", strings.Join([]string{c.service.Name, c.staffName, altegioPrice(c.service, c.lang)}, " · "), c.slot.Start.In(f.loc).Format("02.01.2006 15:04")), Buttons: []BookingButton{{Text: i18n.T(c.lang, "business_flow.booking_confirm_button"), Data: data}}}, nil
}
func altegioPrice(s booking.Service, langs ...string) string {
	if s.PriceMinor <= 0 {
		return i18n.T(flowLang(langs), "business_flow.altegio_price_unknown")
	}
	price := fmt.Sprintf("%d.%02d", s.PriceMinor/100, s.PriceMinor%100)
	if strings.TrimSpace(s.Currency) != "" {
		price += " " + s.Currency
	}
	return price
}
func (f *AltegioFlow) DeleteCompany(connection string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, c := range f.choices {
		if c.connection == connection {
			delete(f.choices, k)
		}
	}
	for k, c := range f.waiting {
		if c.connection == connection {
			delete(f.waiting, k)
		}
	}
	for k, v := range f.markers {
		if v == connection {
			delete(f.markers, k)
		}
	}
	return f.saveMarkers()
}
func (f *AltegioFlow) Tap(ctx context.Context, p Profile, connection string, chat, user int64, data string) (BookingCard, error) {
	if err := altegioIdentity(p, chat, user); err != nil {
		return BookingCard{}, err
	}
	if connection != p.ConnectionID {
		return BookingCard{}, booking.ErrForbidden
	}
	id, ok := strings.CutPrefix(data, "ba:")
	if !ok {
		return BookingCard{}, ErrBookingExpired
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.choices[id]
	if !ok || c.owner != p.OwnerID || c.connection != connection || c.chat != chat || c.user != user || !f.now().Before(c.expires) || c.profileHash != altegioProfileHash(p) || !p.Permission.Allows(c.action) {
		return BookingCard{}, ErrBookingExpired
	}
	delete(f.choices, id)
	provider, err := f.factory(p)
	if err != nil {
		return BookingCard{}, err
	}
	switch c.kind {
	case "service":
		staff, e := provider.Staff(ctx)
		if e != nil {
			return BookingCard{}, e
		}
		card := BookingCard{Text: i18n.T(c.lang, "business_flow.altegio_staff")}
		for _, v := range staff {
			next := c
			next.kind = "staff"
			next.slot.ServiceID = c.service.ID
			next.slot.StaffID = v.ID
			next.staffName = v.Name
			token, e := f.add(next)
			if e != nil {
				return BookingCard{}, e
			}
			card.Buttons = append(card.Buttons, BookingButton{Text: v.Name, Data: token})
			if len(card.Buttons) == 8 {
				break
			}
		}
		return card, nil
	case "manage":
		if c.action == "cancel" {
			c.kind = "confirm_cancel"
			token, e := f.add(c)
			if e != nil {
				return BookingCard{}, e
			}
			return BookingCard{Text: i18n.T(c.lang, "business_flow.altegio_cancel_question", c.slot.Start.In(f.loc).Format("02.01.2006 15:04")), Buttons: []BookingButton{{Text: i18n.T(c.lang, "business_flow.booking_cancel_button"), Data: token}}}, nil
		}
		c.kind = "staff"
		fallthrough
	case "staff":
		slots, e := provider.Slots(ctx, c.slot.ServiceID, c.slot.StaffID, f.now(), f.now().Add(14*24*time.Hour))
		if e != nil {
			return BookingCard{}, e
		}
		card := BookingCard{Text: i18n.T(c.lang, "business_flow.booking_slots")}
		for _, v := range slots {
			if !v.Start.After(f.now()) {
				continue
			}
			next := c
			next.slot = v
			next.kind = "slot"
			token, e := f.add(next)
			if e != nil {
				return BookingCard{}, e
			}
			card.Buttons = append(card.Buttons, BookingButton{Text: v.Start.In(f.loc).Format("02.01 15:04"), Data: token})
			if len(card.Buttons) == 8 {
				break
			}
		}
		if len(card.Buttons) == 0 {
			card.Text = i18n.T(c.lang, "business_flow.booking_no_slots")
		}
		return card, nil
	case "slot":
		if c.action == "reschedule" {
			c.kind = "confirm_reschedule"
			token, e := f.add(c)
			if e != nil {
				return BookingCard{}, e
			}
			return BookingCard{Text: i18n.T(c.lang, "business_flow.altegio_reschedule_question", c.slot.Start.In(f.loc).Format("02.01.2006 15:04")), Buttons: []BookingButton{{Text: i18n.T(c.lang, "business_flow.altegio_reschedule_button"), Data: token}}}, nil
		}
		c.expires = f.now().Add(15 * time.Minute)
		key := f.key(p, chat, user)
		f.waiting[key] = c
		f.markers[key] = connection
		if err := f.saveMarkers(); err != nil {
			delete(f.waiting, key)
			delete(f.markers, key)
			return BookingCard{}, err
		}
		return BookingCard{Text: i18n.T(c.lang, "business_flow.altegio_phone_request")}, nil
	case "confirm_book":
		if !c.slot.Start.After(f.now()) {
			return BookingCard{}, booking.ErrUnavailable
		}
		services, e := provider.Services(ctx)
		if e != nil {
			return BookingCard{}, e
		}
		valid := false
		for _, v := range services {
			if v.ID == c.service.ID && v.PriceMinor == c.service.PriceMinor && v.Name == c.service.Name {
				valid = true
				break
			}
		}
		if !valid {
			return BookingCard{}, ErrBookingExpired
		}
		_, e = provider.Book(ctx, c.slot, booking.Client{TelegramID: user, Phone: c.phone, Name: c.name})
		if e != nil {
			return BookingCard{}, e
		}
		return BookingCard{Kind: "book", Text: i18n.T(c.lang, "business_flow.booking_done", c.slot.Start.In(f.loc).Format("02.01.2006 15:04"))}, nil
	case "confirm_cancel":
		if e := provider.Cancel(ctx, c.bookingID, booking.Client{TelegramID: user}); e != nil {
			return BookingCard{}, e
		}
		return BookingCard{Kind: "cancel", Text: i18n.T(c.lang, "business_flow.booking_cancelled")}, nil
	case "confirm_reschedule":
		if !c.slot.Start.After(f.now()) {
			return BookingCard{}, booking.ErrUnavailable
		}
		if _, e := provider.Reschedule(ctx, c.bookingID, booking.Client{TelegramID: user}, c.slot); e != nil {
			return BookingCard{}, e
		}
		return BookingCard{Kind: "reschedule", Text: i18n.T(c.lang, "business_flow.altegio_rescheduled")}, nil
	}
	return BookingCard{}, errors.New("unsupported booking choice")
}

// WouldMutate is checked by the app's outbound test-mode guard immediately
// before Tap. Unknown or foreign cards fail closed as potentially mutating.
func (f *AltegioFlow) WouldMutate(p Profile, connection string, chat, user int64, data string) bool {
	id, ok := strings.CutPrefix(data, "ba:")
	if !ok {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.choices[id]
	if !ok || c.connection != connection || c.connection != p.ConnectionID || c.owner != p.OwnerID || c.user != user || c.chat != chat || c.profileHash != altegioProfileHash(p) || !f.now().Before(c.expires) {
		return true
	}
	return c.kind == "confirm_book" || c.kind == "confirm_cancel" || c.kind == "confirm_reschedule"
}

// ConfirmedAction identifies a pending confirmation for reporting. The caller
// must record it only after Tap succeeds; this method performs no mutation.
func (f *AltegioFlow) ConfirmedAction(p Profile, connection string, chat, user int64, data string) string {
	id, ok := strings.CutPrefix(data, "ba:")
	if !ok {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.choices[id]
	if !ok || c.connection != connection || connection != p.ConnectionID || c.owner != p.OwnerID || c.chat != chat || c.user != user || c.profileHash != altegioProfileHash(p) || !f.now().Before(c.expires) || !p.Permission.Allows(c.action) {
		return ""
	}
	switch c.kind {
	case "confirm_book":
		return "book"
	case "confirm_cancel":
		return "cancel"
	case "confirm_reschedule":
		return "reschedule"
	}
	return ""
}
