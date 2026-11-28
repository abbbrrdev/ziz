package livecalls

import (
	"errors"
	"time"
)

const almatyZone = "Asia/Almaty"

// CallPolicy restricts calling to hours outside a daily quiet period. Its zero
// value denies all calls; construct it with NewCallPolicy.
type CallPolicy struct {
	location   *time.Location
	quietStart int
	quietEnd   int
}

// NewCallPolicy sets quiet hours in Asia/Almaty. Hours must be in [0, 23]
// and distinct. The quiet interval includes its start and excludes its end.
func NewCallPolicy(quietStart, quietEnd int) (CallPolicy, error) {
	return newCallPolicy(quietStart, quietEnd, time.LoadLocation)
}

func newCallPolicy(quietStart, quietEnd int, loadLocation func(string) (*time.Location, error)) (CallPolicy, error) {
	if quietStart < 0 || quietStart > 23 || quietEnd < 0 || quietEnd > 23 || quietStart == quietEnd {
		return CallPolicy{}, errors.New("invalid quiet hours")
	}
	location, err := loadLocation(almatyZone)
	if err != nil || location == nil {
		return CallPolicy{}, errors.New("cannot load Asia/Almaty time zone")
	}
	return CallPolicy{location: location, quietStart: quietStart, quietEnd: quietEnd}, nil
}

// DefaultCallPolicy uses the 22:00–09:00 Asia/Almaty quiet period.
func DefaultCallPolicy() (CallPolicy, error) {
	return NewCallPolicy(22, 9)
}

// Allows reports whether an attempt may start at the given instant. Attempts
// are numbered from 1: one initial call and at most one retry are allowed.
// Invalid policy state, a zero instant, and invalid attempt numbers are denied.
func (p CallPolicy) Allows(at time.Time, attempt int) bool {
	if p.location == nil || at.IsZero() || attempt < 1 || attempt > 2 ||
		p.quietStart < 0 || p.quietStart > 23 || p.quietEnd < 0 || p.quietEnd > 23 || p.quietStart == p.quietEnd {
		return false
	}
	hour := at.In(p.location).Hour()
	if p.quietStart < p.quietEnd {
		return hour < p.quietStart || hour >= p.quietEnd
	}
	return hour < p.quietStart && hour >= p.quietEnd
}
