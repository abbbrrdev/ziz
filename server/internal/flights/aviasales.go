package flights

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// AviasalesClient talks to Travelpayouts' Aviasales Data API — only
// /aviasales/v3/prices_for_dates (the current, non-deprecated endpoint for
// "cheapest cached fares for these dates"); see flights.md for why the
// older v1 cheap/direct/calendar and v2 matrix endpoints weren't used.
type AviasalesClient struct {
	Token   string
	Marker  string
	BaseURL string
	HTTP    *http.Client
}

// NewAviasalesClient returns nil when token is empty — задача 47's "без
// токена — инструмент не регистрируется" starts here; callers (wireFlights)
// never register the agent tool at all in that case, same convention as
// imagegen.NewOpenAI/photoedit.NewOpenAIEditor.
func NewAviasalesClient(token, marker string) *AviasalesClient {
	if token == "" {
		return nil
	}
	return &AviasalesClient{
		Token: token, Marker: marker, BaseURL: "https://api.travelpayouts.com",
		HTTP: &http.Client{Timeout: 20 * time.Second},
	}
}

type pricesForDatesResponse struct {
	Success bool `json:"success"`
	Data    []struct {
		Origin             string  `json:"origin"`
		Destination        string  `json:"destination"`
		OriginAirport      string  `json:"origin_airport"`
		DestinationAirport string  `json:"destination_airport"`
		Price              float64 `json:"price"`
		Airline            string  `json:"airline"`
		FlightNumber       string  `json:"flight_number"`
		DepartureAt        string  `json:"departure_at"`
		ReturnAt           string  `json:"return_at"`
		Transfers          int     `json:"transfers"`
		ReturnTransfers    int     `json:"return_transfers"`
		Duration           int     `json:"duration"`
		DurationTo         int     `json:"duration_to"`
		DurationBack       int     `json:"duration_back"`
		Link               string  `json:"link"`
	} `json:"data"`
}

func (c *AviasalesClient) PricesForDates(ctx context.Context, q Query) ([]Offer, error) {
	if c == nil {
		return nil, ErrUnsupported
	}
	if q.Origin == "" || q.Destination == "" || q.DepartureAt == "" {
		return nil, fmt.Errorf("flights: origin, destination and departure_at are required")
	}
	currency := q.Currency
	if currency == "" {
		currency = "kzt"
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 30
	}
	params := url.Values{
		"origin":       {q.Origin},
		"destination":  {q.Destination},
		"departure_at": {q.DepartureAt},
		"currency":     {currency},
		"sorting":      {"price"},
		"unique":       {"false"},
		"one_way":      {strconv.FormatBool(q.ReturnAt == "")},
		"direct":       {strconv.FormatBool(q.DirectOnly)},
		"limit":        {strconv.Itoa(limit)},
		"token":        {c.Token},
	}
	if q.ReturnAt != "" {
		params.Set("return_at", q.ReturnAt)
	}
	reqURL := c.BaseURL + "/aviasales/v3/prices_for_dates?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, redact.Secret(err, c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, redact.Secret(err, c.Token)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, redact.Secret(err, c.Token)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, redact.Secret(fmt.Errorf("flights: travelpayouts HTTP %d", resp.StatusCode), c.Token)
	}
	var out pricesForDatesResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("flights: decode response: %w", err)
	}
	offers := make([]Offer, 0, len(out.Data))
	for _, d := range out.Data {
		depart, _ := time.Parse(time.RFC3339, d.DepartureAt)
		var ret time.Time
		if d.ReturnAt != "" {
			ret, _ = time.Parse(time.RFC3339, d.ReturnAt)
		}
		offers = append(offers, Offer{
			Origin: d.Origin, Destination: d.Destination,
			OriginAirport: firstNonEmptyStr(d.OriginAirport, d.Origin), DestinationAirport: firstNonEmptyStr(d.DestinationAirport, d.Destination),
			Price: d.Price, Currency: currency,
			Airline: d.Airline, FlightNumber: d.FlightNumber,
			DepartureAt: depart, ReturnAt: ret,
			Transfers: d.Transfers, ReturnTransfers: d.ReturnTransfers,
			DurationMinutes: firstNonZero(d.Duration, d.DurationTo+d.DurationBack),
			Link:            BuildLink(d.Link, c.Marker),
		})
	}
	return offers, nil
}

func firstNonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func firstNonZero(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}
