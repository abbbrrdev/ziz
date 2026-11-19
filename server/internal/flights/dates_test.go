package flights

import (
	"testing"
	"time"
)

func almaty(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// TestResolveWeekendFridayEvening is задача 47's explicit test: asked on a
// Friday evening, "на выходные" means *this* Friday→Sunday, not next week's.
func TestResolveWeekendFridayEvening(t *testing.T) {
	loc := almaty(t)
	fridayEvening := time.Date(2026, 11, 20, 20, 30, 0, 0, loc) // a Friday
	if fridayEvening.Weekday() != time.Friday {
		t.Fatalf("fixture date isn't a Friday: %v", fridayEvening.Weekday())
	}
	dep, ret, err := Resolve(fridayEvening, loc, DateSpec{Mode: DateWeekend})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2026-11-20" || ret != "2026-11-22" {
		t.Fatalf("dep=%q ret=%q, want 2026-11-20/2026-11-22", dep, ret)
	}
}

// TestResolveWeekendAskedOnSunday is задача 47's other explicit test: asked
// on a Sunday, "на выходные" skips to *next* week's Friday→Sunday — this
// weekend is already over by the time a flight could be booked for it.
func TestResolveWeekendAskedOnSunday(t *testing.T) {
	loc := almaty(t)
	sunday := time.Date(2026, 11, 22, 9, 0, 0, 0, loc)
	if sunday.Weekday() != time.Sunday {
		t.Fatalf("fixture date isn't a Sunday: %v", sunday.Weekday())
	}
	dep, ret, err := Resolve(sunday, loc, DateSpec{Mode: DateWeekend})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2026-11-27" || ret != "2026-11-29" {
		t.Fatalf("dep=%q ret=%q, want 2026-11-27/2026-11-29 (next weekend)", dep, ret)
	}
}

func TestResolveWeekendMidweek(t *testing.T) {
	loc := almaty(t)
	tuesday := time.Date(2026, 11, 17, 12, 0, 0, 0, loc)
	if tuesday.Weekday() != time.Tuesday {
		t.Fatalf("fixture date isn't a Tuesday: %v", tuesday.Weekday())
	}
	dep, ret, err := Resolve(tuesday, loc, DateSpec{Mode: DateWeekend})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2026-11-20" || ret != "2026-11-22" {
		t.Fatalf("dep=%q ret=%q, want this week's Fri/Sun", dep, ret)
	}
}

// TestResolveMonthPicksNextOccurrence is задача 47's "в декабре" case: asked
// in November 2026, December means this same year; asked in January 2027 it
// would mean the next December.
func TestResolveMonthPicksNextOccurrence(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	dep, ret, err := Resolve(now, loc, DateSpec{Mode: DateMonth, Month: "декабрь"})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2026-12" || ret != "" {
		t.Fatalf("dep=%q ret=%q, want 2026-12 one-way", dep, ret)
	}

	// Asking about a month already past this year rolls over to next year.
	now2 := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	dep2, _, err := Resolve(now2, loc, DateSpec{Mode: DateMonth, Month: "январь"})
	if err != nil {
		t.Fatal(err)
	}
	if dep2 != "2027-01" {
		t.Fatalf("dep2=%q, want 2027-01 (January already passed this year)", dep2)
	}
}

// TestResolveRangeRoundTrip is задача 47's "10-17 января" example.
func TestResolveRangeRoundTrip(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	dep, ret, err := Resolve(now, loc, DateSpec{Mode: DateRange, Day: 10, DayEnd: 17, Month: "января"})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2027-01-10" || ret != "2027-01-17" {
		t.Fatalf("dep=%q ret=%q, want 2027-01-10/2027-01-17", dep, ret)
	}
}

func TestResolveExactOneWay(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	dep, ret, err := Resolve(now, loc, DateSpec{Mode: DateExact, Day: 25, Month: "12"})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2026-12-25" || ret != "" {
		t.Fatalf("dep=%q ret=%q, want 2026-12-25 one-way", dep, ret)
	}
}

func TestResolveExplicitYearIsRespected(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	dep, _, err := Resolve(now, loc, DateSpec{Mode: DateExact, Day: 1, Month: "март", Year: 2028})
	if err != nil {
		t.Fatal(err)
	}
	if dep != "2028-03-01" {
		t.Fatalf("dep=%q, want the explicit year honored", dep)
	}
}

func TestResolveBadMonthErrors(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	if _, _, err := Resolve(now, loc, DateSpec{Mode: DateExact, Day: 1, Month: "абырвалг"}); err != ErrBadDate {
		t.Fatalf("err = %v, want ErrBadDate", err)
	}
}

func TestResolveRangeEndBeforeStartErrors(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	if _, _, err := Resolve(now, loc, DateSpec{Mode: DateRange, Day: 20, DayEnd: 10, Month: "декабря"}); err != ErrBadDate {
		t.Fatalf("err = %v, want ErrBadDate", err)
	}
}
