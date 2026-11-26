package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rauan/ziz/internal/flights"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/watch"
)

// flightReNotifyDropFraction is задача 47's "уведомление... при снижении
// ещё на 10%+" — a flight watch alerts again while still below its
// threshold if the price drops this much further below the value it last
// notified at.
const flightReNotifyDropFraction = 0.10

// flightWatchParams is Watch.Params' JSON shape for Source==SourceFlights —
// everything flightWatchSource.Fetch needs to re-run the same search a
// flight_search call already resolved once (origin/destination/dates are
// already real IATA codes and API-ready date strings by the time a watch
// is created — see flightManager.maybeCreateWatch).
type flightWatchParams struct {
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
	DepartureAt string `json:"departure_at"`
	ReturnAt    string `json:"return_at"`
	DirectOnly  bool   `json:"direct_only"`
}

// flightWatchSource implements watch.Source — registered into
// watchManager.sources only once both ZIZ_WATCHERS and ZIZ_FLIGHTS are on
// (see wireFlights).
type flightWatchSource struct {
	provider flights.Provider
}

func (flightWatchSource) Name() string { return watch.SourceFlights }

func (s *flightWatchSource) Fetch(ctx context.Context, w watch.Watch) ([]watch.Item, error) {
	var p flightWatchParams
	if err := json.Unmarshal([]byte(w.Params), &p); err != nil {
		return nil, fmt.Errorf("flights watch: bad params: %w", err)
	}
	offers, err := s.provider.PricesForDates(ctx, flights.Query{
		Origin: p.Origin, Destination: p.Destination, DepartureAt: p.DepartureAt, ReturnAt: p.ReturnAt,
		OneWay: p.ReturnAt == "", DirectOnly: p.DirectOnly, Currency: "KZT",
	})
	if err != nil {
		return nil, err
	}
	best, ok := flights.CheapestOverall(offers)
	if !ok {
		return nil, fmt.Errorf("flights watch: no offers found for %s-%s", p.Origin, p.Destination)
	}
	return []watch.Item{{ID: "flight-" + w.ID, Title: p.Origin + " → " + p.Destination, Price: best.Price, URL: best.Link}}, nil
}

// CreateFlightWatch starts a threshold watch for a route задача 46's
// flight_search already resolved (city names → IATA, date phrase → API-
// ready strings) — it never re-resolves anything itself. Reuses the same
// per-owner active-watch limit (ZIZ_WATCHERS_PER_USER) every other watch
// kind does; задача 47 explicitly wants "5 активных слежений на человека",
// which is exactly today's default.
func (wm *watchManager) CreateFlightWatch(_ context.Context, owner, origin, destination, departureAt, returnAt string, directOnly bool, threshold float64) (watch.Watch, error) {
	if n, limit := wm.store.CountActive(owner), wm.a.cfg.WatchersPerUser; n >= limit {
		return watch.Watch{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] already %d active watches (max %d) — stop one (watch_cancel) to add a new one", n, limit)
	}
	params, err := json.Marshal(flightWatchParams{Origin: origin, Destination: destination, DepartureAt: departureAt, ReturnAt: returnAt, DirectOnly: directOnly})
	if err != nil {
		return watch.Watch{}, err
	}
	now := wm.a.now()
	// Baked in now, in the owner's language, not translated later: it's
	// reused verbatim in every future notification (watch.go) and in
	// watch_list, both delivered straight by the scheduler/poller, never
	// through the model.
	query := i18n.T(wm.a.userLang(owner), "watch.flight_query", origin, destination, threshold)
	return wm.store.Create(watch.Watch{
		Owner: owner, Query: query, Source: watch.SourceFlights,
		URL:                  flights.SearchURL(origin, destination, departureAt, returnAt, wm.a.cfg.FlightsMarker),
		Currency:             "KZT",
		Threshold:            threshold,
		ThresholdDirection:   "below",
		ReNotifyDropFraction: flightReNotifyDropFraction,
		Params:               string(params),
		ExpiresAt:            now.AddDate(0, 0, wm.a.cfg.WatchExpiryDays),
	})
}
