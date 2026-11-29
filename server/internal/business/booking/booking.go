// Package booking defines the company-scoped booking backend.
package booking

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound    = errors.New("booking: not found")
	ErrForbidden   = errors.New("booking: client does not own booking")
	ErrUnavailable = errors.New("booking: slot unavailable")
	ErrInvalid     = errors.New("booking: invalid request")
)

type Service struct {
	ID, Name   string
	PriceMinor int64
	Currency   string
	Duration   time.Duration
}
type Staff struct{ ID, Name string }
type Slot struct {
	ServiceID, StaffID string
	Start              time.Time
}

// TelegramID must come from the authenticated channel. A phone is an identity
// only when verified, or when a provider has bound it to an authenticated
// Telegram user and a booking created by that same user through Ziz.
type Client struct {
	Name          string
	TelegramID    int64
	Phone         string
	PhoneVerified bool
}
type Appointment struct {
	ID     string
	Slot   Slot
	Client Client
}

// BookingProvider instances are scoped to one company. Callers must resolve
// the instance from the authenticated company, not an untrusted model argument.
type BookingProvider interface {
	Services(context.Context) ([]Service, error)
	Staff(context.Context) ([]Staff, error)
	Slots(context.Context, string, string, time.Time, time.Time) ([]Slot, error)
	Book(context.Context, Slot, Client) (Appointment, error)
	Reschedule(context.Context, string, Client, Slot) (Appointment, error)
	Cancel(context.Context, string, Client) error
	FindClientBookings(context.Context, Client) ([]Appointment, error)
}
