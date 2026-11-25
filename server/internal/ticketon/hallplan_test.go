package ticketon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const widgetJSON = `{"session_id":3127358,"hall_version_id":5796,
 "sectors":[{"id":15755929,"name":"1","seats":[
   {"seat_sku_id":1070935413,"row":"3","num":"8","x":502,"y":90,"h":16,"w":16,"rotate":0},
   {"seat_sku_id":1070935462,"row":"3","num":"9","x":520,"y":90,"h":16,"w":16,"rotate":0},
   {"seat_sku_id":1070935999,"row":"1","num":"1","x":10,"y":10,"h":16,"w":16,"rotate":0}
 ]}]}`

const dynamicJSON = `{"hall_version_id":5796,
 "tariffs":[{"tariff_id":139267911,"name":"Основное","type":"by_seats","currency":"KZT",
   "total_quota":106,"available_quota":106,"color":"#4ebc73",
   "price_info":[
     {"category":"standard","type":"price","price":1500,"service_fee":100,"price_with_service_fee":1600,"localized_name":"Взрослый"},
     {"category":"student","type":"price","price":1000,"service_fee":100,"price_with_service_fee":1100,"localized_name":"Студенческий"},
     {"category":"child","type":"none","service_fee":0,"price_with_service_fee":0,"localized_name":"Детский"}]}],
 "sectors":[{"id":15755929,"status":"active","total_count":106,"total_busy":1,
   "seats":[
     {"seat_sku_id":1070935413,"free_slots":1,"tariff_id":139267911},
     {"seat_sku_id":1070935462,"free_slots":0,"tariff_id":139267911}
   ]}]}`

// TestHallPlanJoinsWidgetAndDynamicBySKU: 1070935999 is in the widget but
// missing from dynamic (never seen on a real response, but the join must not
// panic or fabricate an entry for it) — it should simply be dropped.
func TestHallPlanJoinsWidgetAndDynamicBySKU(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/widget"):
			w.Write([]byte(widgetJSON))
		case strings.HasSuffix(r.URL.Path, "/dynamic"):
			w.Write([]byte(dynamicJSON))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	plan, err := c.HallPlan(context.Background(), 3127358)
	if err != nil {
		t.Fatal(err)
	}
	if plan.HallVersionID != 5796 {
		t.Fatalf("hall version = %d, want 5796", plan.HallVersionID)
	}
	if len(plan.Seats) != 2 {
		t.Fatalf("expected the dynamic-less seat to be dropped, got %d seats: %+v", len(plan.Seats), plan.Seats)
	}
	free, ok := plan.Seat("3", "8")
	if !ok || !free.Free() {
		t.Fatalf("seat 3/8 should be free: %+v ok=%v", free, ok)
	}
	if free.SectorID != 15755929 {
		t.Fatalf("SectorID must come from the parent sector, got %d", free.SectorID)
	}
	taken, ok := plan.Seat("3", "9")
	if !ok || taken.Free() {
		t.Fatalf("seat 3/9 should be taken: %+v ok=%v", taken, ok)
	}
	if _, ok := plan.Seat("1", "1"); ok {
		t.Fatal("seat missing from dynamic must not resolve")
	}

	discounts := plan.DiscountsFor(free)
	if len(discounts) != 2 {
		t.Fatalf("expected 2 sellable discounts (child is type=none), got %+v", discounts)
	}
	var sawStudent bool
	for _, d := range discounts {
		if d.Category == "student" {
			sawStudent = true
			if d.Name != "Студенческий" || d.Price != 1100 || d.ParentPrice != 1000 {
				t.Fatalf("student discount = %+v", d)
			}
		}
		if d.Category == "child" {
			t.Fatalf("child tariff has type=none and must be excluded: %+v", d)
		}
	}
	if !sawStudent {
		t.Fatalf("student discount missing: %+v", discounts)
	}
}
