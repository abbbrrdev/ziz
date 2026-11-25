package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/flights"
	"github.com/rauan/ziz/internal/watch"
)

type fakeFlightsProvider struct {
	offers []flights.Offer
	err    error
	calls  int
	gotQ   flights.Query
}

func (f *fakeFlightsProvider) PricesForDates(_ context.Context, q flights.Query) ([]flights.Offer, error) {
	f.calls++
	f.gotQ = q
	return f.offers, f.err
}

func sampleOffers() []flights.Offer {
	return []flights.Offer{
		{Origin: "NQZ", Destination: "ALA", Price: 15000, Airline: "KC", Transfers: 1, DepartureAt: mustParseTime("2026-12-05T06:00:00+06:00"), DurationMinutes: 90, Link: "https://aviasales.kz/search/1"},
		{Origin: "NQZ", Destination: "ALA", Price: 12000, Airline: "DV", Transfers: 0, DepartureAt: mustParseTime("2026-12-05T10:00:00+06:00"), DurationMinutes: 95, Link: "https://aviasales.kz/search/2"},
		{Origin: "NQZ", Destination: "ALA", Price: 9800, Airline: "KC", Transfers: 2, DepartureAt: mustParseTime("2026-12-05T14:00:00+06:00"), DurationMinutes: 180, Link: "https://aviasales.kz/search/3"},
	}
}

func mustParseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// newFlightsTestApp reuses newWatchTestApp's wiring (watch store + manager
// on a fixed clock) and adds a *flightManager on top of it, mirroring
// wireFlights without going through ZIZ_FLIGHTS config parsing.
func newFlightsTestApp(t *testing.T, now time.Time, provider flights.Provider) (*app, *flightManager, *fakeIMessage) {
	t.Helper()
	a, wm, im := newWatchTestApp(t, `{"match":true,"reason":"ok"}`, now)
	fm := &flightManager{a: a, r: router{im: im}, rich: nil, provider: provider}
	a.flightsManager = fm
	a.agent.SetFlightActions(fm)
	wm.sources[watch.SourceFlights] = &flightWatchSource{provider: provider}
	return a, fm, im
}

func TestFlightSearchRanksOffersAndSendsReply(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{offers: sampleOffers()}
	_, fm, im := newFlightsTestApp(t, now, provider)

	note, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Астана", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "декабря",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "3 options") {
		t.Fatalf("note = %q", note)
	}
	if provider.gotQ.Origin != "NQZ" || provider.gotQ.Destination != "ALA" || provider.gotQ.DepartureAt != "2026-12-05" {
		t.Fatalf("query = %+v", provider.gotQ)
	}
	if len(im.sent) == 0 {
		t.Fatal("no reply was sent")
	}
	reply := im.sent[len(im.sent)-1]
	if !strings.Contains(reply, "9800") || !strings.Contains(reply, "12000") {
		t.Fatalf("reply = %q, want the cheapest and the promoted direct offer", reply)
	}
	if !strings.Contains(reply, "Цены из кэша Aviasales") {
		t.Fatalf("reply = %q, want the cache disclaimer", reply)
	}
}

func TestFlightSearchUnknownCityAsksAgain(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{offers: sampleOffers()}
	_, fm, _ := newFlightsTestApp(t, now, provider)
	_, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Неизвестноград", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "декабря",
	})
	if err == nil || !strings.Contains(err.Error(), "couldn't understand city") {
		t.Fatalf("err = %v", err)
	}
	if provider.calls != 0 {
		t.Fatal("must never call the provider for an unresolved city")
	}
}

func TestFlightSearchBadDateAsksAgain(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{offers: sampleOffers()}
	_, fm, _ := newFlightsTestApp(t, now, provider)
	_, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Астана", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "абырвалг",
	})
	if err == nil {
		t.Fatal("want an error for an unparseable month")
	}
	if provider.calls != 0 {
		t.Fatal("must never call the provider for an unresolved date")
	}
}

// TestFlightSearchNothingUnderLimitShowsCheapest is задача 47: "если ничего
// не нашлось дешевле лимита — показать самый дешёвый вариант".
func TestFlightSearchNothingUnderLimitShowsCheapest(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{offers: sampleOffers()}
	_, fm, im := newFlightsTestApp(t, now, provider)
	note, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Астана", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "декабря", MaxPrice: 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "0 options") {
		t.Fatalf("note = %q", note)
	}
	reply := im.sent[len(im.sent)-1]
	if !strings.Contains(reply, "Дешевле 5000") || !strings.Contains(reply, "9800") {
		t.Fatalf("reply = %q, want the cheapest overall offer surfaced", reply)
	}
}

func TestFlightSearchDirectOnlyFilters(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{offers: sampleOffers()}
	_, fm, im := newFlightsTestApp(t, now, provider)
	note, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Астана", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "декабря", DirectOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "1 options") {
		t.Fatalf("note = %q, want exactly the one direct offer", note)
	}
	reply := im.sent[len(im.sent)-1]
	if strings.Contains(reply, "9800") {
		t.Fatalf("reply = %q, must not include a non-direct offer", reply)
	}
}

func TestFlightSearchNoOffersAtAll(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	provider := &fakeFlightsProvider{}
	_, fm, im := newFlightsTestApp(t, now, provider)
	if _, err := fm.Search(context.Background(), "+77011234567", agent.FlightSearchRequest{
		Origin: "Астана", Destination: "Алматы", DateMode: "exact", Day: 5, Month: "декабря",
	}); err != nil {
		t.Fatal(err)
	}
	reply := im.sent[len(im.sent)-1]
	if !strings.Contains(reply, "Не нашёл билетов") {
		t.Fatalf("reply = %q", reply)
	}
}
