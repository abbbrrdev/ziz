package app

import (
	"testing"

	"github.com/rauan/ziz/internal/kino"
)

func TestBestFreeSeatsPicksSeatsClosestToCenterAndSkipsTaken(t *testing.T) {
	plan := kino.HallPlan{Seats: []kino.Seat{
		{Row: "1", Place: "1", X: 0, Y: 0, Status: 1},    // far corner, free
		{Row: "5", Place: "8", X: 5, Y: 5, Status: 1},    // center, free
		{Row: "5", Place: "9", X: 6, Y: 5, Status: 1},    // near center, free
		{Row: "5", Place: "10", X: 5, Y: 6, Status: 2},   // near center but taken
		{Row: "9", Place: "18", X: 10, Y: 10, Status: 1}, // far corner, free
	}}
	got := bestFreeSeats(plan, 2)
	if len(got) != 2 {
		t.Fatalf("expected 2 seats, got %d: %+v", len(got), got)
	}
	for _, s := range got {
		if !s.Free() {
			t.Fatalf("bestFreeSeats returned a taken seat: %+v", s)
		}
	}
	// The two seats nearest the geometric center (computed over ALL seats,
	// not just free ones) should be row 5 place 8 and row 5 place 9.
	byLabel := map[string]bool{}
	for _, s := range got {
		byLabel[s.Row+"/"+s.Place] = true
	}
	if !byLabel["5/8"] || !byLabel["5/9"] {
		t.Fatalf("expected seats 5/8 and 5/9 nearest center, got %+v", got)
	}
}

func TestBestFreeSeatsHandlesNoFreeSeats(t *testing.T) {
	plan := kino.HallPlan{Seats: []kino.Seat{{Row: "1", Place: "1", Status: 2}}}
	if got := bestFreeSeats(plan, 6); len(got) != 0 {
		t.Fatalf("expected no seats, got %+v", got)
	}
}

func TestBestFreeSeatsHandlesEmptyHall(t *testing.T) {
	if got := bestFreeSeats(kino.HallPlan{}, 6); got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
}
