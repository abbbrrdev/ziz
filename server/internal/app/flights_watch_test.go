package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/flights"
	"github.com/rauan/ziz/internal/watch"
)

// mutableFlightsProvider lets a test move the cheapest price between
// wm.checkOne calls, same shape as watch_test.go's NBK rate test mutating
// its fake feed's rate.
type mutableFlightsProvider struct{ price float64 }

func (p *mutableFlightsProvider) PricesForDates(context.Context, flights.Query) ([]flights.Offer, error) {
	return []flights.Offer{{Price: p.price, Link: "https://aviasales.kz/search/x"}}, nil
}

// TestFlightWatchThresholdCrossingAndFurtherDrop is задача 47: "уведомление
// один раз при пересечении порога и при снижении ещё на 10%+".
func TestFlightWatchThresholdCrossingAndFurtherDrop(t *testing.T) {
	start := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	_, wm, im := newWatchTestApp(t, "{}", start)
	provider := &mutableFlightsProvider{price: 25000}
	wm.sources[watch.SourceFlights] = &flightWatchSource{provider: provider}

	w, err := wm.CreateFlightWatch(context.Background(), "+77011234567", "NQZ", "ALA", "2026-12-05", "", false, 20000)
	if err != nil {
		t.Fatal(err)
	}

	tick := func(price float64) {
		provider.price = price
		wm.checkOne(context.Background(), w, start.Add(time.Minute))
		start = start.Add(time.Minute)
	}

	tick(25000) // baseline, above threshold — no alert
	if len(im.sent) != 0 {
		t.Fatalf("sent = %v, want no alert on the baseline", im.sent)
	}
	tick(19000) // crosses below 20000 — first alert
	if len(im.sent) != 1 {
		t.Fatalf("sent = %v, want exactly one alert on the crossing", im.sent)
	}
	tick(18500) // still below threshold, but not 10% under 19000 (17100) — no alert yet
	if len(im.sent) != 1 {
		t.Fatalf("sent = %v, want no alert for a small further move", im.sent)
	}
	tick(17000) // 17000 <= 19000*0.9 (17100) — a further 10%+ drop alerts again
	if len(im.sent) != 2 {
		t.Fatalf("sent = %v, want a second alert on the further 10%% drop", im.sent)
	}
	tick(16900) // not yet another 10% below 17000 (15300) — no alert
	if len(im.sent) != 2 {
		t.Fatalf("sent = %v, want no alert for another small move", im.sent)
	}
	for _, text := range im.sent {
		if !strings.Contains(text, "Нашёл дешевле") || !strings.Contains(text, flightsCacheNote("ru")) {
			t.Fatalf("notification text = %q", text)
		}
	}
}

func TestFlightWatchPerUserLimit(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	a, wm, _ := newWatchTestApp(t, "{}", now)
	a.cfg.WatchersPerUser = 5
	for i := 0; i < 5; i++ {
		if _, err := wm.CreateFlightWatch(context.Background(), "+77011234567", "NQZ", "ALA", "2026-12-05", "", false, 20000); err != nil {
			t.Fatalf("watch %d: %v", i, err)
		}
	}
	if _, err := wm.CreateFlightWatch(context.Background(), "+77011234567", "NQZ", "ALA", "2026-12-06", "", false, 20000); err == nil {
		t.Fatal("want an error once the per-user limit is reached")
	}
}

// TestFlightWatchCancelViaBiletySubstring is задача 47: "перестань следить
// за билетами" must resolve without any new cancel code — every flight
// watch's Query starts with "билеты", matching watch_cancel's existing
// substring search.
func TestFlightWatchCancelViaBiletySubstring(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	_, wm, _ := newWatchTestApp(t, "{}", now)
	if _, err := wm.CreateFlightWatch(context.Background(), "+77011234567", "NQZ", "ALA", "2026-12-05", "", false, 20000); err != nil {
		t.Fatal(err)
	}
	matched, err := wm.Cancel("+77011234567", "билеты")
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) != 1 {
		t.Fatalf("matched = %v, want exactly one flight watch", matched)
	}
	if len(wm.List("+77011234567")) != 0 {
		t.Fatal("watch must be gone after cancel")
	}
}

// TestMyDataDeletesFlightWatchesToo confirms задача 47's "удаление «удали
// все мои данные» удаляет и слежения" — already true for every watch
// source via watches.DeleteAll, not something flights needed its own code
// for; this test just pins that fact against regression.
func TestMyDataDeletesFlightWatchesToo(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	a, wm, _ := newWatchTestApp(t, "{}", now)
	if _, err := wm.CreateFlightWatch(context.Background(), "+77011234567", "NQZ", "ALA", "2026-12-05", "", false, 20000); err != nil {
		t.Fatal(err)
	}
	if len(wm.List("+77011234567")) != 1 {
		t.Fatal("setup: watch not created")
	}
	if _, err := a.watches.DeleteAll("+77011234567"); err != nil {
		t.Fatal(err)
	}
	if len(wm.List("+77011234567")) != 0 {
		t.Fatal("flight watch survived a mydata delete-all")
	}
}
