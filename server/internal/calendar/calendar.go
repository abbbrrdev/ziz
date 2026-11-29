// Package calendar gives Ziz a place to put confirmed bookings and answer
// "what's on my calendar" / "when am I free": either the person's own Google
// Calendar (incremental OAuth scope on top of internal/google) or a built-in
// calendar of Ziz's own (data/calendar.json) for people without Google,
// viewable through a secret ICS subscription link (internal/calendar/ics.go).
//
// Both sources implement the same Provider interface, so tools and the
// booking hooks (outreach, voice) don't need to know which one they're
// talking to — see Service.Provider in service.go.
package calendar

import (
	"context"
	"errors"
	"slices"
	"time"
)

var ErrEventNotFound = errors.New("calendar event not found")

// Event is a calendar entry, independent of where it's stored.
type Event struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Location string    `json:"location,omitempty"` // address, if any — used for the "time to leave" reminder
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Notes    string    `json:"notes,omitempty"`
}

// Range is a busy (or free) time window.
type Range struct {
	Start time.Time
	End   time.Time
}

// Overlaps reports whether r and o share any time.
func (r Range) Overlaps(o Range) bool { return r.Start.Before(o.End) && o.Start.Before(r.End) }

// Provider is one calendar backend: the built-in Ziz calendar or Google Calendar.
type Provider interface {
	List(ctx context.Context, from, to time.Time) ([]Event, error)
	FreeBusy(ctx context.Context, from, to time.Time) ([]Range, error)
	Get(ctx context.Context, id string) (Event, error)
	Create(ctx context.Context, e Event) (Event, error)
	Update(ctx context.Context, e Event) (Event, error)
	Delete(ctx context.Context, id string) error
}

// busyFromEvents turns a list of events into sorted, merged busy ranges —
// the shared FreeBusy implementation for the local provider (Google has its
// own freeBusy.query endpoint instead).
func busyFromEvents(events []Event) []Range {
	ranges := make([]Range, len(events))
	for i, e := range events {
		ranges[i] = Range{Start: e.Start, End: e.End}
	}
	return mergeRanges(ranges)
}

func mergeRanges(ranges []Range) []Range {
	if len(ranges) == 0 {
		return nil
	}
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b Range) int { return a.Start.Compare(b.Start) })
	out := []Range{sorted[0]}
	for _, r := range sorted[1:] {
		last := &out[len(out)-1]
		if r.Start.After(last.End) {
			out = append(out, r)
			continue
		}
		if r.End.After(last.End) {
			last.End = r.End
		}
	}
	return out
}

// FreeSlots returns the gaps in [windowStart, windowEnd) not covered by busy,
// soonest first. busy need not be sorted or merged.
func FreeSlots(windowStart, windowEnd time.Time, busy []Range) []Range {
	if !windowStart.Before(windowEnd) {
		return nil
	}
	merged := mergeRanges(busy)
	var out []Range
	cursor := windowStart
	for _, b := range merged {
		if b.End.Compare(cursor) <= 0 {
			continue
		}
		if b.Start.Compare(windowEnd) >= 0 {
			break
		}
		if b.Start.After(cursor) {
			out = append(out, Range{Start: cursor, End: b.Start})
		}
		if b.End.After(cursor) {
			cursor = b.End
		}
	}
	if cursor.Before(windowEnd) {
		out = append(out, Range{Start: cursor, End: windowEnd})
	}
	return out
}
