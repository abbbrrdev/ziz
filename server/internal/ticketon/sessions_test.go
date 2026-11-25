package ticketon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sessionsMovieJSON = `{"sessions":[{
   "id":3127358,"time":"2026-11-24T22:00:00+05:00",
   "format":"2D","language":"Қазақша",
   "min_price_with_service_fee":"1100","sales_status":"on_sale",
   "hall_id":969557,"hall_name":"1","venue_id":619,"venue_name":"Kinoforum",
   "address":"ул. Сейфуллина, 617, ТРЦ «Forum Almaty»","city":{"id":2,"name":"Алматы"}}],
 "meta":{"total_sessions":51}}`

func TestSessionsParsesShowtimesAndQueryParams(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write([]byte(sessionsMovieJSON))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	date := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	sessions, err := c.Sessions(context.Background(), 13158, date, CityAlmaty)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	s := sessions[0]
	if s.ID != 3127358 || s.Format != "2D" || s.VenueID != 619 || s.Venue != "Kinoforum" || s.CityID != 2 {
		t.Fatalf("unexpected session: %+v", s)
	}
	if !strings.Contains(gotQuery, "id=13158") || !strings.Contains(gotQuery, "date_day=2026-11-24") || !strings.Contains(gotQuery, "city_id=2") {
		t.Fatalf("query = %q, missing expected params", gotQuery)
	}
}
