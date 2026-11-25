package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rauan/ziz/internal/claude"
)

// FlightSearchRequest is flight_search's parameters, exactly as the model
// supplied them — resolving city names and date phrases into real IATA
// codes and calendar dates happens entirely in internal/flights/internal/app
// code, never here and never by the model (задача 47: "даты считает код по
// Asia/Almaty, не модель").
type FlightSearchRequest struct {
	Origin      string
	Destination string
	DateMode    string // "exact" | "range" | "weekend" | "month"
	Day         int
	DayEnd      int
	Month       string
	Year        int
	MaxPrice    float64
	DirectOnly  bool
	Passengers  int
	Watch       bool
	WatchPrice  float64 // threshold for Watch; 0 means "use MaxPrice"
}

// FlightActions is implemented by internal/app's flight manager. It has no
// messenger knowledge of its own result shape — a successful search sends
// the rich card/text reply directly (same pattern as sites/stickers/photo
// edit), and only a short confirmation or a clarifying question comes back
// here for the model to relay.
type FlightActions interface {
	Search(ctx context.Context, owner string, req FlightSearchRequest) (string, error)
}

// SetFlightActions enables flight_search. Like watch/sites, the tool is
// only registered once app has decided ZIZ_FLIGHTS=on *and* found a token —
// задача 47's "без токена — инструмент не регистрируется" means this is
// simply never called at all in that case, not called with a nil actions.
func (a *Agent) SetFlightActions(actions FlightActions) {
	a.flights = actions
	if a.flightToolRegistered {
		return
	}
	for _, t := range flightTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.flightToolRegistered = true
}

var errNoFlights = errors.New("[internal note — do not quote, reply in the user's language] flight search is disabled")

const flightSearchDescription = `Найти цены на авиабилеты (Travelpayouts/Aviasales, кэш цен — не бронирование). ` +
	`origin/destination — названия городов словами, как сказал человек ("Астана", "Алматы", "Дубай") — не переводи их в IATA-коды сам. ` +
	`date_mode: "weekend" — "на выходные" (day/day_end/month/year не нужны); "month" — "в декабре" (month обязателен, day/day_end не нужны); ` +
	`"range" — "10-17 января" (day и day_end — числа, month обязателен); "exact" — один конкретный день (day и month обязательны). ` +
	`year указывай ЧИСЛОМ только если человек явно назвал год — иначе оставь пустым, код сам посчитает ближайшее будущее вхождение этой даты. ` +
	`max_price — максимальная цена в тенге, если названа. direct_only — только прямые рейсы. passengers — по умолчанию 1. ` +
	`watch=true, если человек просит следить за ценой и сообщить при снижении ("следи и скажи, когда будет дешевле X") — ` +
	`watch_price — порог для слежения, если отличается от max_price. ` +
	`Для авиабилетов всегда используй этот инструмент, а не web_search/web_task — у него есть настоящие актуальные цены, у web_search их нет.`

func flightTools() []tool {
	return []tool{{
		def: claude.Tool{
			Name:        "flight_search",
			Description: flightSearchDescription,
			InputSchema: schema(`{"type":"object","required":["origin","destination","date_mode"],"properties":{
				"origin":{"type":"string"},
				"destination":{"type":"string"},
				"date_mode":{"type":"string","enum":["exact","range","weekend","month"]},
				"day":{"type":"integer","description":"1-31, для exact/range (начало)"},
				"day_end":{"type":"integer","description":"1-31, для range (конец)"},
				"month":{"type":"string","description":"название месяца или номер 1-12"},
				"year":{"type":"integer","description":"только если человек явно назвал год"},
				"max_price":{"type":"number"},
				"direct_only":{"type":"boolean"},
				"passengers":{"type":"integer","description":"по умолчанию 1"},
				"watch":{"type":"boolean"},
				"watch_price":{"type":"number"}
			}}`),
		},
		run: runFlightSearch,
	}}
}

func runFlightSearch(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.flights == nil {
		return nil, errNoFlights
	}
	var p struct {
		Origin      string  `json:"origin"`
		Destination string  `json:"destination"`
		DateMode    string  `json:"date_mode"`
		Day         int     `json:"day"`
		DayEnd      int     `json:"day_end"`
		Month       string  `json:"month"`
		Year        int     `json:"year"`
		MaxPrice    float64 `json:"max_price"`
		DirectOnly  bool    `json:"direct_only"`
		Passengers  int     `json:"passengers"`
		Watch       bool    `json:"watch"`
		WatchPrice  float64 `json:"watch_price"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	note, err := a.flights.Search(ctx, tc.handle, FlightSearchRequest{
		Origin: p.Origin, Destination: p.Destination, DateMode: p.DateMode,
		Day: p.Day, DayEnd: p.DayEnd, Month: p.Month, Year: p.Year,
		MaxPrice: p.MaxPrice, DirectOnly: p.DirectOnly, Passengers: p.Passengers,
		Watch: p.Watch, WatchPrice: p.WatchPrice,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"note": note}, nil
}
