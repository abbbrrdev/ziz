package app

import (
	"testing"
	"time"

	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/widget"
)

func TestMajorityPlaceTypePicksMostCommonZone(t *testing.T) {
	seats := []kino.Seat{
		{PlaceTypeID: "standard"}, {PlaceTypeID: "standard"}, {PlaceTypeID: "standard"},
		{PlaceTypeID: "vip"},
	}
	if got := majorityPlaceType(seats); got != "standard" {
		t.Fatalf("majorityPlaceType = %q, want %q", got, "standard")
	}
}

func TestMajorityPlaceTypeHandlesEmpty(t *testing.T) {
	if got := majorityPlaceType(nil); got != "" {
		t.Fatalf("majorityPlaceType(nil) = %q, want empty", got)
	}
}

// TestBuildSeatmapRowsSortsRowsNumerically is the regression test for a bug
// where rows printed in kino.kz's own lexicographic order ("1","10","11",
// "12","13","2","3",…) instead of screen order, because plan.Seats already
// arrives grouped that way and buildSeatmapRows only kept first-seen order.
func TestBuildSeatmapRowsSortsRowsNumerically(t *testing.T) {
	plan := kino.HallPlan{Seats: []kino.Seat{
		{Row: "1", Place: "1", X: 1, Status: 1},
		{Row: "10", Place: "1", X: 1, Status: 1},
		{Row: "11", Place: "1", X: 1, Status: 1},
		{Row: "2", Place: "1", X: 1, Status: 1},
		{Row: "3", Place: "1", X: 1, Status: 1},
	}}
	rows := buildSeatmapRows(plan)
	var labels []string
	for _, r := range rows {
		labels = append(labels, r.Label)
	}
	want := []string{"1", "2", "3", "10", "11"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Fatalf("labels = %v, want %v", labels, want)
		}
	}
}

// TestBuildSeatmapRowsOrdersByXAndClassifiesStatus is also the regression
// test for a bug where the mobile seatmap used kino.Seat.X — the hall's raw
// on-screen pixel coordinate — directly as a grid column, instead of the
// seat's own Place number: real X values are in the hundreds/thousands and
// unrelated to seat count, so almost every row rendered empty off-screen.
// Place is what actually carries the aisle gap (7 → 11), so X (pixel,
// hundreds) here is deliberately unrelated in scale and order to Place.
func TestBuildSeatmapRowsOrdersByXAndClassifiesStatus(t *testing.T) {
	plan := kino.HallPlan{Seats: []kino.Seat{
		{Row: "1", Place: "7", X: 512, PlaceTypeID: "standard", Status: 1},
		{Row: "1", Place: "1", X: 140, PlaceTypeID: "standard", Status: 1},
		{Row: "1", Place: "11", X: 820, PlaceTypeID: "standard", Status: 2}, // taken
		{Row: "10", Place: "1", X: 140, PlaceTypeID: "vip", Status: 1},      // other zone
	}}
	rows := buildSeatmapRows(plan)
	if len(rows) != 2 || rows[0].Label != "1" || rows[1].Label != "10" {
		t.Fatalf("expected rows in first-seen order [1,10], got %+v", rows)
	}
	row1 := rows[0].Seats
	if len(row1) != 3 || row1[0].Place != "1" || row1[1].Place != "7" || row1[2].Place != "11" {
		t.Fatalf("row 1 seats not ordered by X: %+v", row1)
	}
	if row1[0].Col != 1 || row1[1].Col != 7 || row1[2].Col != 11 {
		t.Fatalf("Col must come from Place, not the pixel X: %+v", row1)
	}
	if row1[2].Status != widget.SeatTaken {
		t.Fatalf("taken seat status = %q, want taken", row1[2].Status)
	}
	if rows[1].Seats[0].Status == row1[0].Status {
		t.Fatalf("a different price zone must not share the standard zone's status: %+v", rows[1].Seats[0])
	}
}

func TestSendKinoSeatmapMobileCapturesFullGrid(t *testing.T) {
	a := &app{}
	cap := mobileapi.NewCapture("tg:1", "ru")
	ctx := mobileapi.WithCapture(t.Context(), cap)
	plan := kino.HallPlan{Seats: []kino.Seat{
		{Row: "5", Place: "8", X: 8, PlaceTypeID: "standard", Status: 1},
		{Row: "5", Place: "9", X: 9, PlaceTypeID: "standard", Status: 2},
	}}
	if !a.sendKinoSeatmapMobile(ctx, "Зал 1", "tg:1", plan) {
		t.Fatal("expected sendKinoSeatmapMobile to capture when owner matches")
	}
	msgs := cap.Messages("chat", mobileapi.Author{}, func() string { return "id" }, time.Now())
	if len(msgs) != 1 || msgs[0].Type != "seatmap" || len(msgs[0].Rows) == 0 {
		t.Fatalf("expected one seatmap message, got %+v", msgs)
	}
	if got := msgs[0].Rows[0].Seats[1].Status; got != "taken" {
		t.Fatalf("mobile status = %q, want %q", got, "taken")
	}
}

func TestSendKinoSeatmapMobileSkipsWhenOwnerMismatched(t *testing.T) {
	a := &app{}
	cap := mobileapi.NewCapture("tg:1", "ru")
	ctx := mobileapi.WithCapture(t.Context(), cap)
	if a.sendKinoSeatmapMobile(ctx, "Зал 1", "tg:2", kino.HallPlan{Seats: []kino.Seat{{Row: "1", Place: "1"}}}) {
		t.Fatal("must not capture for a different owner")
	}
}

func TestKinoSeatmapRegistryRoundTrip(t *testing.T) {
	reg := newKinoSeatmapRegistry()
	ctxInfo := kinoSeatmapContext{Owner: "tg:1", MovieID: 12405, Expires: time.Now().Add(time.Hour)}
	reg.put(100, 200, ctxInfo)

	got, ok := reg.get(100, 200)
	if !ok || got.Owner != "tg:1" || got.MovieID != 12405 {
		t.Fatalf("get = %+v, ok=%v", got, ok)
	}
	if _, ok := reg.get(100, 999); ok {
		t.Fatal("unrelated message id must not resolve")
	}
}

func TestKinoSeatmapRegistryExpires(t *testing.T) {
	reg := newKinoSeatmapRegistry()
	reg.put(1, 1, kinoSeatmapContext{Owner: "tg:1", Expires: time.Now().Add(-time.Minute)})
	if _, ok := reg.get(1, 1); ok {
		t.Fatal("expired context must not resolve")
	}
}
