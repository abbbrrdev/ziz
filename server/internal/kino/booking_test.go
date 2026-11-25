package kino

import "testing"

func TestSeatFree(t *testing.T) {
	if !(Seat{Status: 1}).Free() {
		t.Fatal("status 1 must be free")
	}
	if (Seat{Status: 2}).Free() {
		t.Fatal("status 2 must not be free")
	}
}

func TestSalesClosed(t *testing.T) {
	closedPage := "Продажа на этот сеанс закрыта кинотеатром\nКинотеатр закрыл продажу билетов на этот сеанс. Пожалуйста, выберите другое время или другой кинотеатр.\n← Выбрать другой сеанс"
	if !SalesClosed(closedPage) {
		t.Fatal("expected the cinema's closed-sales banner to be detected")
	}
	if SalesClosed("Ряд 5, место 8 — свободно") {
		t.Fatal("a normal ticket page must not be reported as sales-closed")
	}
}

func TestHallPlanSeatLookup(t *testing.T) {
	plan := HallPlan{Seats: []Seat{
		{Row: "5", Place: "8", Status: 1},
		{Row: "5", Place: "9", Status: 2},
	}}
	s, ok := plan.Seat("5", "8")
	if !ok || !s.Free() {
		t.Fatalf("expected free seat 5/8, got %+v ok=%v", s, ok)
	}
	if _, ok := plan.Seat("1", "1"); ok {
		t.Fatal("seat 1/1 should not exist")
	}
}

func TestHallPlanDiscountsForPrefersZoneIDMatch(t *testing.T) {
	plan := HallPlan{
		Discounts: []Discount{
			{DiscountID: "adult", ZoneID: "zoneA", PlaceTypeID: "otherA"},
			{DiscountID: "student", ZoneID: "zoneA", PlaceTypeID: "otherA"},
			{DiscountID: "vip", ZoneID: "zoneB", PlaceTypeID: "otherB"},
		},
	}
	seat := Seat{PlaceTypeID: "zoneA"}
	got := plan.DiscountsFor(seat)
	if len(got) != 2 {
		t.Fatalf("expected 2 discounts matching zoneA, got %+v", got)
	}
}

func TestHallPlanDiscountsForFallsBackToPlaceTypeID(t *testing.T) {
	plan := HallPlan{
		Discounts: []Discount{
			{DiscountID: "adult", ZoneID: "unrelated", PlaceTypeID: "zoneA"},
		},
	}
	seat := Seat{PlaceTypeID: "zoneA"}
	got := plan.DiscountsFor(seat)
	if len(got) != 1 || got[0].DiscountID != "adult" {
		t.Fatalf("expected fallback match on place_type_id, got %+v", got)
	}
}

func TestDecodeTRPCBatchUnwrapsResult(t *testing.T) {
	body := []byte(`[{"result":{"data":{"json":{"message":"success","status":true,"result":{"reservation_id":"r1","reservation_number":"123","amount":2200}}}}}]`)
	var out ReserveResult
	if err := decodeTRPCBatch(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.ReservationID != "r1" || out.ReservationNumber != "123" || out.Amount != 2200 {
		t.Fatalf("decoded = %+v", out)
	}
}

func TestDecodeTRPCBatchReturnsErrorOnFailureStatus(t *testing.T) {
	body := []byte(`[{"result":{"data":{"json":{"message":"место уже занято","status":false}}}}]`)
	var out ReserveResult
	if err := decodeTRPCBatch(body, &out); err == nil {
		t.Fatal("expected error on status:false")
	}
}

func TestDecodeTRPCBatchReturnsErrorOnEmptyResult(t *testing.T) {
	body := []byte(`[{"error":{"message":"boom"}}]`)
	var out ReserveResult
	if err := decodeTRPCBatch(body, &out); err == nil {
		t.Fatal("expected error on empty batch result")
	}
}
