package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const samplePricesForDatesJSON = `{"success":true,"data":[
	{"origin":"NQZ","destination":"ALA","origin_airport":"NQZ","destination_airport":"ALA",
	 "price":12500,"airline":"KC","flight_number":"871","departure_at":"2026-12-05T06:00:00+06:00",
	 "transfers":0,"return_transfers":0,"duration":90,"link":"/search/NQZ0512ALA1"},
	{"origin":"NQZ","destination":"ALA","origin_airport":"NQZ","destination_airport":"ALA",
	 "price":9800,"airline":"DV","flight_number":"300","departure_at":"2026-12-05T10:00:00+06:00",
	 "transfers":1,"return_transfers":0,"duration":180,"link":"/search/NQZ0512ALA2"}
]}`

func TestAviasalesClientParsesOffersAndBuildsLink(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write([]byte(samplePricesForDatesJSON))
	}))
	defer srv.Close()

	c := NewAviasalesClient("test-token", "555")
	c.BaseURL = srv.URL
	offers, err := c.PricesForDates(context.Background(), Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-05", Currency: "kzt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != 2 {
		t.Fatalf("len(offers) = %d, want 2", len(offers))
	}
	if offers[0].Price != 12500 || offers[0].Transfers != 0 || offers[0].Airline != "KC" {
		t.Fatalf("offers[0] = %+v", offers[0])
	}
	if offers[0].Link != "https://aviasales.kz/search/NQZ0512ALA1?marker=555" {
		t.Fatalf("link = %q", offers[0].Link)
	}
	if !strings.Contains(gotQuery, "token=test-token") || !strings.Contains(gotQuery, "origin=NQZ") || !strings.Contains(gotQuery, "one_way=true") {
		t.Fatalf("query = %q", gotQuery)
	}
}

func TestAviasalesClientRoundTripSetsOneWayFalse(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write([]byte(`{"success":true,"data":[]}`))
	}))
	defer srv.Close()
	c := NewAviasalesClient("test-token", "")
	c.BaseURL = srv.URL
	if _, err := c.PricesForDates(context.Background(), Query{Origin: "ALA", Destination: "DXB", DepartureAt: "2027-01-10", ReturnAt: "2027-01-17"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "one_way=false") || !strings.Contains(gotQuery, "return_at=2027-01-17") {
		t.Fatalf("query = %q", gotQuery)
	}
}

func TestAviasalesClientNilIsUnsupported(t *testing.T) {
	var c *AviasalesClient
	if _, err := c.PricesForDates(context.Background(), Query{Origin: "A", Destination: "B", DepartureAt: "2026-12-01"}); err != ErrUnsupported {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
	if NewAviasalesClient("", "") != nil {
		t.Fatal("NewAviasalesClient with an empty token should return nil")
	}
}

func TestAviasalesClientRequiresOriginDestinationDeparture(t *testing.T) {
	c := NewAviasalesClient("test-token", "")
	if _, err := c.PricesForDates(context.Background(), Query{}); err == nil {
		t.Fatal("want an error for a Query missing required fields")
	}
}

// TestAviasalesClientNeverLogsTokenOnError is задача 47's "токен никогда не
// в логах" — an HTTP failure's error text must not contain the token.
func TestAviasalesClientNeverLogsTokenOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	const secretToken = "super-secret-token-xyz"
	c := NewAviasalesClient(secretToken, "")
	c.BaseURL = srv.URL
	_, err := c.PricesForDates(context.Background(), Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-05"})
	if err == nil {
		t.Fatal("want an error for HTTP 500")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked the token: %v", err)
	}
}

func TestAviasalesClientNeverLogsTokenOnTransportError(t *testing.T) {
	const secretToken = "super-secret-token-xyz"
	c := NewAviasalesClient(secretToken, "")
	c.BaseURL = "http://127.0.0.1:1" // nothing listens here — a connection error
	_, err := c.PricesForDates(context.Background(), Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-05"})
	if err == nil {
		t.Fatal("want a transport error")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked the token: %v", err)
	}
}
