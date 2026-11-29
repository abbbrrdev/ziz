package booking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAltegioCatalogAndFailClosed(t *testing.T) {
	count := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "Bearer partner" {
			t.Error("authorization")
		}
		switch r.URL.Path {
		case "/api/v1/book_services/12":
			w.Write([]byte(`{"success":true,"data":{"services":[{"id":1,"title":"Cut","price_min":1000,"price_max":1000}]}}`))
		case "/api/v1/book_staff/12":
			w.Write([]byte(`{"success":true,"data":[{"id":2,"name":"A"}]}`))
		case "/api/v1/book_times/12/2/2026-12-01":
			if r.URL.Query().Get("service_ids[]") != "1" {
				t.Error("service filter")
			}
			w.Write([]byte(`{"success":true,"data":[{"datetime":"2026-12-01T10:00:00Z"}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	a, err := NewAltegio(s.URL+"/api/v1", "12", "partner", "company", s.Client(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	services, err := a.Services(ctx)
	if err != nil || len(services) != 1 || services[0].PriceMinor != 100000 {
		t.Fatalf("services %v %v", services, err)
	}
	staff, err := a.Staff(ctx)
	if err != nil || len(staff) != 1 {
		t.Fatalf("staff %v %v", staff, err)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	slots, err := a.Slots(ctx, "1", "2", start, start.Add(24*time.Hour))
	if err != nil || len(slots) != 1 {
		t.Fatalf("slots %v %v", slots, err)
	}
	_, err = a.Book(ctx, slots[0], Client{Phone: "+123", PhoneVerified: true})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if err = a.Cancel(ctx, "1", Client{Phone: "+123"}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("unexpected request: %d", count)
	}
}
func TestUnverifiedPhoneCannotClaimMockBooking(t *testing.T) {
	slot := Slot{ServiceID: "s", StaffID: "a", Start: time.Now()}
	m := NewMock([]Service{{ID: "s", Duration: time.Hour}}, nil, []Slot{slot})
	a, err := m.Book(context.Background(), slot, Client{Phone: "+123", PhoneVerified: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(context.Background(), a.ID, Client{Phone: "+123"}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}
