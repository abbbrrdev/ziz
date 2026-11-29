package businessmode

import (
	"errors"
	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
)

type bookingSnapshot struct {
	Signature    string                `json:"signature"`
	Appointments []booking.Appointment `json:"appointments"`
}

func OpenBookingFlow(dir string, key []byte) (*BookingFlow, error) {
	if err := crypt.RequireKey(key, "business_bookings.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f := NewBookingFlow()
	f.path = filepath.Join(dir, "business_bookings.json")
	f.key = append([]byte(nil), key...)
	if err := crypt.LoadJSON(f.path, f.key, "business-bookings", &f.ledger); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if f.ledger == nil {
		f.ledger = map[string]bookingSnapshot{}
	}
	return f, nil
}
func (f *BookingFlow) save() error {
	if f.path == "" {
		return nil
	}
	return crypt.SaveJSON(f.path, f.key, "business-bookings", f.ledger)
}
