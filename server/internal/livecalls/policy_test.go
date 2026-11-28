package livecalls

import (
	"errors"
	"testing"
	"time"
)

func TestCallPolicyBoundaries(t *testing.T) {
	p, err := DefaultCallPolicy()
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(almatyZone)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		hour, minute, second int
		allowed              bool
	}{
		{8, 59, 59, false}, {9, 0, 0, true}, {21, 59, 59, true}, {22, 0, 0, false}, {0, 0, 0, false},
	} {
		instant := time.Date(2026, 11, 28, tt.hour, tt.minute, tt.second, 0, loc)
		if got := p.Allows(instant.UTC(), 1); got != tt.allowed {
			t.Errorf("%02d:%02d:%02d: got %v, want %v", tt.hour, tt.minute, tt.second, got, tt.allowed)
		}
	}
}

func TestCallPolicySameDayAndAttempts(t *testing.T) {
	p, err := NewCallPolicy(12, 14)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(almatyZone)
	if err != nil {
		t.Fatal(err)
	}
	at := func(hour int) time.Time { return time.Date(2026, 11, 28, hour, 0, 0, 0, loc) }
	if !p.Allows(at(11), 1) || p.Allows(at(12), 1) || !p.Allows(at(14), 2) {
		t.Fatal("same-day interval or allowed retry incorrect")
	}
	for _, attempt := range []int{-1, 0, 3, 100} {
		if p.Allows(at(11), attempt) {
			t.Errorf("attempt %d allowed", attempt)
		}
	}
	if p.Allows(time.Time{}, 1) || (CallPolicy{}).Allows(at(11), 1) {
		t.Fatal("invalid state allowed")
	}
}

func TestCallPolicyFailsClosed(t *testing.T) {
	for _, hours := range [][2]int{{-1, 9}, {24, 9}, {22, -1}, {22, 24}, {9, 9}} {
		p, err := NewCallPolicy(hours[0], hours[1])
		if err == nil || p.Allows(time.Now(), 1) {
			t.Errorf("invalid hours %v did not fail closed", hours)
		}
	}
	for _, load := range []func(string) (*time.Location, error){
		func(string) (*time.Location, error) { return nil, errors.New("unavailable") },
		func(string) (*time.Location, error) { return nil, nil },
	} {
		p, err := newCallPolicy(22, 9, load)
		if err == nil || p.Allows(time.Now(), 1) {
			t.Fatal("unavailable timezone did not fail closed")
		}
	}
}
