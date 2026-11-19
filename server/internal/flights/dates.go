package flights

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DateMode is задача 47's own closed vocabulary for what the person asked
// for — the agent tool fills in only the fields that mode needs; everything
// else about turning that into real calendar dates happens in Resolve, in
// code, never in the model (see tools.go/persona.go note and the task's own
// "даты считает код по Asia/Almaty, не модель").
type DateMode string

const (
	DateExact   DateMode = "exact"   // Day/Month(/Year): one specific day
	DateRange   DateMode = "range"   // Day..DayEnd of Month(/Year): "10-17 января"
	DateWeekend DateMode = "weekend" // the next upcoming Friday→Sunday
	DateMonth   DateMode = "month"   // the whole of Month(/Year): "в декабре"
)

// DateSpec is what the agent tool resolves a date phrase into — raw day
// numbers and a month name/number, no year unless the person was explicit
// about one; Resolve picks "this year if still ahead of now, else next
// year" the same way a person reading a calendar would.
// Round-trip vs one-way is not a DateSpec field: Resolve's own returnAt
// result already says so unambiguously (""  = one-way) — Weekend always
// returns a Friday→Sunday pair, Range always returns start→end, Exact and
// Month never have a return date to offer.
type DateSpec struct {
	Mode   DateMode
	Day    int    // 1-31, for Exact/Range's start
	DayEnd int    // 1-31, for Range's end; 0 means "not a range"
	Month  string // Russian month name (any case) or "1".."12"/"01".."12"; "" for Weekend
	Year   int    // 0 means "figure it out"
}

var ErrBadDate = fmt.Errorf("не понял дату — назови точный день или месяц")

var russianMonths = map[string]time.Month{
	"январь": time.January, "января": time.January, "янв": time.January, "01": time.January, "1": time.January,
	"февраль": time.February, "февраля": time.February, "фев": time.February, "02": time.February, "2": time.February,
	"март": time.March, "марта": time.March, "03": time.March, "3": time.March,
	"апрель": time.April, "апреля": time.April, "апр": time.April, "04": time.April, "4": time.April,
	"май": time.May, "мая": time.May, "05": time.May, "5": time.May,
	"июнь": time.June, "июня": time.June, "06": time.June, "6": time.June,
	"июль": time.July, "июля": time.July, "07": time.July, "7": time.July,
	"август": time.August, "августа": time.August, "авг": time.August, "08": time.August, "8": time.August,
	"сентябрь": time.September, "сентября": time.September, "сен": time.September, "09": time.September, "9": time.September,
	"октябрь": time.October, "октября": time.October, "окт": time.October, "10": time.October,
	"ноябрь": time.November, "ноября": time.November, "ноя": time.November, "11": time.November,
	"декабрь": time.December, "декабря": time.December, "дек": time.December, "12": time.December,
}

func parseMonth(raw string) (time.Month, bool) {
	m, ok := russianMonths[strings.ToLower(strings.TrimSpace(raw))]
	return m, ok
}

// nextOccurrence picks the first date on or after "after" (midnight, loc)
// matching month/day — this year if that hasn't passed yet, otherwise next
// year. day==0 is treated as the 1st, for a month-only lookup.
func nextOccurrence(after time.Time, loc *time.Location, month time.Month, day int) time.Time {
	if day == 0 {
		day = 1
	}
	today := time.Date(after.Year(), after.Month(), after.Day(), 0, 0, 0, 0, loc)
	candidate := time.Date(after.Year(), month, day, 0, 0, 0, 0, loc)
	if candidate.Before(today) {
		candidate = time.Date(after.Year()+1, month, day, 0, 0, 0, 0, loc)
	}
	return candidate
}

// nextWeekendFriday returns the next upcoming Friday relative to now — today
// itself if today is already Friday, otherwise the next one; asking on a
// Saturday or Sunday skips to *next* week's Friday (this weekend is already
// underway/over by the time a flight could be booked for it).
func nextWeekendFriday(now time.Time, loc *time.Location) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	offset := (int(time.Friday) - int(today.Weekday()) + 7) % 7
	return today.AddDate(0, 0, offset)
}

// Resolve turns spec into API-ready departure_at/return_at strings — "" for
// returnAt means a one-way search. now/loc anchor every relative
// calculation to "right now, Asia/Almaty" per задача 47.
func Resolve(now time.Time, loc *time.Location, spec DateSpec) (departureAt, returnAt string, err error) {
	switch spec.Mode {
	case DateWeekend:
		friday := nextWeekendFriday(now, loc)
		sunday := friday.AddDate(0, 0, 2)
		return friday.Format(time.DateOnly), sunday.Format(time.DateOnly), nil

	case DateMonth:
		month, ok := parseMonth(spec.Month)
		if !ok {
			return "", "", ErrBadDate
		}
		year := spec.Year
		if year == 0 {
			year = nextOccurrence(now, loc, month, 1).Year()
		}
		return fmt.Sprintf("%04d-%02d", year, int(month)), "", nil

	case DateExact:
		month, ok := parseMonth(spec.Month)
		if !ok || spec.Day < 1 || spec.Day > 31 {
			return "", "", ErrBadDate
		}
		d := resolvedDate(now, loc, spec.Year, month, spec.Day)
		return d.Format(time.DateOnly), "", nil

	case DateRange:
		month, ok := parseMonth(spec.Month)
		if !ok || spec.Day < 1 || spec.Day > 31 || spec.DayEnd < spec.Day || spec.DayEnd > 31 {
			return "", "", ErrBadDate
		}
		start := resolvedDate(now, loc, spec.Year, month, spec.Day)
		end := time.Date(start.Year(), month, spec.DayEnd, 0, 0, 0, 0, loc)
		if end.Before(start) { // the range crosses into the next month (rare, e.g. "28 января - 2 февраля" mis-typed as one month) — treat as invalid rather than guess
			return "", "", ErrBadDate
		}
		return start.Format(time.DateOnly), end.Format(time.DateOnly), nil

	default:
		return "", "", fmt.Errorf("неизвестный режим даты %q", spec.Mode)
	}
}

func resolvedDate(now time.Time, loc *time.Location, year int, month time.Month, day int) time.Time {
	if year != 0 {
		return time.Date(year, month, day, 0, 0, 0, 0, loc)
	}
	return nextOccurrence(now, loc, month, day)
}

// ParseInt is a tiny helper the agent tool uses to accept either a numeric
// or textual day field from the model without a second schema type.
func ParseInt(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil
}
