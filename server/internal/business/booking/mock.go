package booking

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"
)

// Mock is an in-memory provider for tests and pilots. A separate instance must
// be used for each company; its contents do not survive process restarts.
type Mock struct {
	mu       sync.Mutex
	services []Service
	staff    []Staff
	slots    []Slot
	bookings map[string]Appointment
}

func NewMock(services []Service, staff []Staff, slots []Slot) *Mock {
	return &Mock{services: slices.Clone(services), staff: slices.Clone(staff), slots: slices.Clone(slots), bookings: make(map[string]Appointment)}
}
func (m *Mock) Services(ctx context.Context) ([]Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.services), nil
}
func (m *Mock) Staff(ctx context.Context) ([]Staff, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.staff), nil
}
func (m *Mock) Slots(ctx context.Context, service, staff string, from, to time.Time) ([]Slot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !from.Before(to) {
		return nil, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []Slot
	for _, s := range m.slots {
		if (service == "" || s.ServiceID == service) && (staff == "" || s.StaffID == staff) && !s.Start.Before(from) && s.Start.Before(to) && m.available(s, "") {
			result = append(result, s)
		}
	}
	return result, nil
}
func sameSlot(a, b Slot) bool {
	return a.ServiceID == b.ServiceID && a.StaffID == b.StaffID && a.Start.Equal(b.Start)
}
func (m *Mock) available(slot Slot, except string) bool {
	found := false
	for _, s := range m.slots {
		if sameSlot(s, slot) {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	// Slots are precomputed; overlapping intervals for a staff member conflict,
	// even when they are advertised as different services.
	duration := func(id string) time.Duration {
		for _, s := range m.services {
			if s.ID == id {
				return s.Duration
			}
		}
		return 0
	}
	d := duration(slot.ServiceID)
	if d <= 0 {
		return false
	}
	for id, b := range m.bookings {
		if id != except && b.Slot.StaffID == slot.StaffID && slot.Start.Before(b.Slot.Start.Add(duration(b.Slot.ServiceID))) && b.Slot.Start.Before(slot.Start.Add(d)) {
			return false
		}
	}
	return true
}
func validClient(c Client) bool {
	return c.TelegramID != 0 || (c.PhoneVerified && strings.TrimSpace(c.Phone) != "")
}
func owns(a, b Client) bool {
	return (a.TelegramID != 0 && a.TelegramID == b.TelegramID) || (a.PhoneVerified && b.PhoneVerified && a.Phone != "" && a.Phone == b.Phone)
}
func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func (m *Mock) Book(ctx context.Context, slot Slot, c Client) (Appointment, error) {
	if err := ctx.Err(); err != nil {
		return Appointment{}, err
	}
	if !validClient(c) {
		return Appointment{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.available(slot, "") {
		return Appointment{}, ErrUnavailable
	}
	id, err := randomID()
	if err != nil {
		return Appointment{}, err
	}
	a := Appointment{ID: id, Slot: slot, Client: c}
	m.bookings[id] = a
	return a, nil
}
func (m *Mock) Reschedule(ctx context.Context, id string, c Client, slot Slot) (Appointment, error) {
	if err := ctx.Err(); err != nil {
		return Appointment{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.bookings[id]
	if !ok {
		return Appointment{}, ErrNotFound
	}
	if !validClient(c) || !owns(a.Client, c) {
		return Appointment{}, ErrForbidden
	}
	if !m.available(slot, id) {
		return Appointment{}, ErrUnavailable
	}
	a.Slot = slot
	m.bookings[id] = a
	return a, nil
}
func (m *Mock) Cancel(ctx context.Context, id string, c Client) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.bookings[id]
	if !ok {
		return ErrNotFound
	}
	if !validClient(c) || !owns(a.Client, c) {
		return ErrForbidden
	}
	delete(m.bookings, id)
	return nil
}
func (m *Mock) FindClientBookings(ctx context.Context, c Client) ([]Appointment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validClient(c) {
		return nil, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Appointment
	for _, a := range m.bookings {
		if owns(a.Client, c) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b Appointment) int { return a.Slot.Start.Compare(b.Slot.Start) })
	return out, nil
}

var _ BookingProvider = (*Mock)(nil)
