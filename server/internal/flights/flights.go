// Package flights is задача 47: searching cached flight prices (Travelpayouts
// / Aviasales Data API) and turning them into a short list of offers Ziz can
// show. It never books anything — покупка идёт на сайте продавца по ссылке;
// this package only finds and ranks cached prices.
package flights

import (
	"context"
	"errors"
	"time"
)

// Offer is one cached fare, already in the shape a reply needs — no raw
// provider JSON leaks past aviasales.go.
type Offer struct {
	Origin             string // IATA
	Destination        string // IATA
	OriginAirport      string // IATA, may differ from Origin for a multi-airport city
	DestinationAirport string
	Price              float64
	Currency           string // "KZT"
	Airline            string // IATA carrier code
	FlightNumber       string
	DepartureAt        time.Time
	ReturnAt           time.Time // zero for a one-way offer
	Transfers          int
	ReturnTransfers    int
	DurationMinutes    int
	Link               string // full https://aviasales.kz/... URL, marker already applied
}

// Query is one priced-dates request. DepartureAt/ReturnAt are already
// resolved, API-ready strings ("YYYY-MM-DD" or month-only "YYYY-MM") — see
// dates.go; a Provider must never guess at a date phrase itself.
type Query struct {
	Origin      string
	Destination string
	DepartureAt string
	ReturnAt    string // "" means one-way
	OneWay      bool
	DirectOnly  bool
	Currency    string // "KZT"
	Limit       int
}

// Provider is the seam задача 47 asked for — a fake in tests, AviasalesClient
// for the real Travelpayouts Data API.
type Provider interface {
	PricesForDates(ctx context.Context, q Query) ([]Offer, error)
}

// ErrUnsupported is what a nil/unconfigured Provider implies — ZIZ_FLIGHTS=on
// without ZIZ_FLIGHTS_TOKEN. Callers check for a nil Provider themselves
// (same convention as imagegen.Provider/photoedit.Editor) — тool не
// регистрируется без токена, so this is mostly a defensive fallback.
var ErrUnsupported = errors.New("поиск авиабилетов сейчас не настроен")
