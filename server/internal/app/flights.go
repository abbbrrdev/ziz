package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/flights"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/watch"
)

// wireFlights registers flight_search (задача 47) — but only when a token
// is actually configured: "без токена — инструмент не регистрируется" is
// stronger than most other optional features (которые регистрируются и
// вежливо отказывают), so an unconfigured ZIZ_FLIGHTS=on just logs and
// never calls agent.SetFlightActions at all.
func (a *app) wireFlights(r router, rm *richManager) error {
	if !a.cfg.Flights {
		return nil
	}
	client := flights.NewAviasalesClient(a.cfg.FlightsToken, a.cfg.FlightsMarker)
	if client == nil {
		a.log.Warn("flights: ZIZ_FLIGHTS=on but ZIZ_FLIGHTS_TOKEN is empty — flight_search not registered")
		return nil
	}
	cached := flights.NewCache(client, a.now)
	fm := &flightManager{a: a, r: r, rich: rm, provider: cached}
	a.flightsManager = fm
	a.agent.SetFlightActions(fm)
	if a.watchManager != nil {
		a.watchManager.sources[watch.SourceFlights] = &flightWatchSource{provider: cached}
	}
	return nil
}

// flightManager implements agent.FlightActions. It never books anything —
// покупка на сайте продавца по ссылке — and only ever reads cached prices.
type flightManager struct {
	a        *app
	r        router
	rich     *richManager
	provider flights.Provider
}

func flightsCacheNote(lang string) string { return i18n.T(lang, "flights.cache_note") }

func (m *flightManager) Search(ctx context.Context, owner string, req agent.FlightSearchRequest) (string, error) {
	origin, ok := flights.ResolveCity(req.Origin)
	if !ok {
		return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't understand city %q — be more specific (e.g. Almaty or ALA)", req.Origin)
	}
	destination, ok := flights.ResolveCity(req.Destination)
	if !ok {
		return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't understand city %q — be more specific (e.g. Dubai or DXB)", req.Destination)
	}
	spec, err := dateSpecFromRequest(req)
	if err != nil {
		return "", err
	}
	departureAt, returnAt, err := flights.Resolve(m.a.now(), m.a.cfg.Location, spec)
	if err != nil {
		return "", err
	}
	q := flights.Query{
		Origin: origin, Destination: destination, DepartureAt: departureAt, ReturnAt: returnAt,
		OneWay: returnAt == "", DirectOnly: req.DirectOnly, Currency: "KZT",
	}

	offers, err := m.provider.PricesForDates(ctx, q)
	if err != nil {
		return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't find flights: %w", err)
	}
	if _, err := m.a.usage.RecordContext(usage.With(ctx, owner, usage.FeatureFlights),
		usage.Event{Provider: "travelpayouts", Model: "prices_for_dates", Requests: 1}); err != nil {
		m.a.log.Warn("flights: record usage", "owner", owner, "err", err)
	}

	routeLabel := origin + " → " + destination
	ranked := flights.Rank(offers, req.MaxPrice, req.DirectOnly)
	shown := len(ranked)
	if shown == 0 {
		m.replyNothingBelowLimit(ctx, owner, routeLabel, req.MaxPrice, offers)
	} else {
		m.reply(ctx, owner, routeLabel, ranked)
	}

	note := fmt.Sprintf("[internal note — do not quote, reply in the user's language] showed %d options %s", shown, routeLabel)
	if req.Watch {
		note += "; " + m.maybeCreateWatch(ctx, owner, origin, destination, departureAt, returnAt, req)
	}
	return note, nil
}

func (m *flightManager) replyNothingBelowLimit(ctx context.Context, owner, routeLabel string, maxPrice float64, offers []flights.Offer) {
	lang := m.a.userLang(owner)
	best, ok := flights.CheapestOverall(offers)
	if !ok {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "flights.none_found", routeLabel, flightsCacheNote(lang)))
		return
	}
	var text string
	if maxPrice > 0 {
		text = i18n.T(lang, "flights.cheapest_below_limit_missing", maxPrice, routeLabel, flightOfferLine(best, lang))
	} else {
		text = i18n.T(lang, "flights.cheapest_overall", routeLabel, flightOfferLine(best, lang))
	}
	_ = m.r.Send(ctx, owner, text+"\n\n"+flightsCacheNote(lang))
}

// reply shows the ranked offers as a rich card (Telegram) or plain text
// (WhatsApp/iMessage) — rich.Options needs at least 2 items, so a single
// surviving offer always goes out as plain text instead.
func (m *flightManager) reply(ctx context.Context, owner, routeLabel string, offers []flights.Offer) {
	lang := m.a.userLang(owner)
	if len(offers) == 1 {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "flights.tickets_title", routeLabel)+":\n"+flightOfferLine(offers[0], lang)+"\n\n"+flightsCacheNote(lang))
		return
	}
	items := make([]rich.Option, len(offers))
	for i, o := range offers {
		items[i] = rich.Option{Title: flightOfferTitle(o), Subtitle: flightOfferSubtitle(o, lang), Price: i18n.T(lang, "flights.price_from", o.Price), URL: o.Link}
	}
	opts := rich.Options{Title: i18n.T(lang, "flights.tickets_title", routeLabel), Items: items, Note: flightsCacheNote(lang), Ephemeral: true}
	if m.rich == nil {
		_ = m.r.Send(ctx, owner, opts.PlainList())
		return
	}
	if err := m.rich.ShowOptions(ctx, owner, nil, opts); err != nil {
		m.a.log.Warn("flights: show options", "owner", owner, "err", err)
		_ = m.r.Send(ctx, owner, opts.PlainList())
	}
}

func (m *flightManager) maybeCreateWatch(ctx context.Context, owner, origin, destination, departureAt, returnAt string, req agent.FlightSearchRequest) string {
	threshold := req.WatchPrice
	if threshold <= 0 {
		threshold = req.MaxPrice
	}
	if threshold <= 0 {
		return "watch not created: price threshold needed"
	}
	if m.a.watchManager == nil {
		return "watches disabled (need ZIZ_WATCHERS=on)"
	}
	_, err := m.a.watchManager.CreateFlightWatch(ctx, owner, origin, destination, departureAt, returnAt, req.DirectOnly, threshold)
	if err != nil {
		return "watch not created: " + err.Error()
	}
	return fmt.Sprintf("watch created, threshold %.0f KZT", threshold)
}

func dateSpecFromRequest(req agent.FlightSearchRequest) (flights.DateSpec, error) {
	mode := flights.DateMode(strings.ToLower(strings.TrimSpace(req.DateMode)))
	switch mode {
	case flights.DateWeekend, flights.DateMonth, flights.DateRange, flights.DateExact:
	default:
		return flights.DateSpec{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't understand what dates to search — say the exact day, month or \"for a weekend\"")
	}
	return flights.DateSpec{Mode: mode, Day: req.Day, DayEnd: req.DayEnd, Month: req.Month, Year: req.Year}, nil
}

func flightOfferTitle(o flights.Offer) string {
	return o.DepartureAt.Format("02.01 15:04")
}

func flightOfferSubtitle(o flights.Offer, lang string) string {
	var b strings.Builder
	b.WriteString(o.Airline)
	if o.Transfers == 0 {
		b.WriteString(" · " + i18n.T(lang, "flights.direct"))
	} else {
		b.WriteString(" · " + i18n.T(lang, "flights.transfers", o.Transfers))
	}
	if !o.ReturnAt.IsZero() {
		b.WriteString(" · " + i18n.T(lang, "flights.return_at", o.ReturnAt.Format("02.01 15:04")))
	}
	return b.String()
}

func flightOfferLine(o flights.Offer, lang string) string {
	arrival := o.DepartureAt
	if o.DurationMinutes > 0 {
		arrival = o.DepartureAt.Add(time.Duration(o.DurationMinutes) * time.Minute)
	}
	direct := i18n.T(lang, "flights.direct")
	if o.Transfers > 0 {
		direct = i18n.T(lang, "flights.transfers", o.Transfers)
	}
	line := fmt.Sprintf("%s, %s–%s, %s, %s, %s",
		o.DepartureAt.Format("02.01"), o.DepartureAt.Format("15:04"), arrival.Format("15:04"), o.Airline, direct, i18n.T(lang, "flights.price_from", o.Price))
	if o.Link != "" {
		line += "\n" + o.Link
	}
	return line
}
