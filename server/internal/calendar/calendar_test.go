package calendar

import (
	"testing"
	"time"
)

func t9(h, m int) time.Time { return time.Date(2026, 11, 13, h, m, 0, 0, time.UTC) } // a Friday

func rng(h1, m1, h2, m2 int) Range { return Range{Start: t9(h1, m1), End: t9(h2, m2)} }

func TestFreeSlotsNoBusy(t *testing.T) {
	got := FreeSlots(t9(9, 0), t9(22, 0), nil)
	if len(got) != 1 || !got[0].Start.Equal(t9(9, 0)) || !got[0].End.Equal(t9(22, 0)) {
		t.Fatalf("%+v", got)
	}
}

func TestFreeSlotsBasic(t *testing.T) {
	busy := []Range{rng(12, 0, 13, 0), rng(18, 0, 19, 30)}
	got := FreeSlots(t9(9, 0), t9(22, 0), busy)
	want := []Range{rng(9, 0, 12, 0), rng(13, 0, 18, 0), rng(19, 30, 22, 0)}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) {
			t.Fatalf("slot %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestFreeSlotsOverlappingBusyMerged(t *testing.T) {
	busy := []Range{rng(12, 0, 14, 0), rng(13, 0, 15, 0)} // overlapping
	got := FreeSlots(t9(9, 0), t9(22, 0), busy)
	want := []Range{rng(9, 0, 12, 0), rng(15, 0, 22, 0)}
	if len(got) != 2 || !got[0].End.Equal(want[0].End) || !got[1].Start.Equal(want[1].Start) {
		t.Fatalf("got %+v", got)
	}
}

func TestFreeSlotsBusyCoversWholeWindow(t *testing.T) {
	busy := []Range{rng(0, 0, 23, 59)}
	if got := FreeSlots(t9(9, 0), t9(22, 0), busy); len(got) != 0 {
		t.Fatalf("got %+v, want no free slots", got)
	}
}

func TestFreeSlotsBusyOutsideWindowIgnored(t *testing.T) {
	busy := []Range{{Start: t9(6, 0), End: t9(8, 0)}, {Start: t9(23, 0), End: t9(23, 59)}}
	got := FreeSlots(t9(9, 0), t9(22, 0), busy)
	if len(got) != 1 || !got[0].Start.Equal(t9(9, 0)) || !got[0].End.Equal(t9(22, 0)) {
		t.Fatalf("got %+v", got)
	}
}

func TestFreeSlotsInvalidWindow(t *testing.T) {
	if got := FreeSlots(t9(12, 0), t9(9, 0), nil); got != nil {
		t.Fatalf("got %+v, want nil for an empty/reversed window", got)
	}
}

func TestBusyFromEventsMerges(t *testing.T) {
	events := []Event{
		{Start: t9(10, 0), End: t9(11, 0)},
		{Start: t9(10, 30), End: t9(12, 0)}, // overlaps the first
		{Start: t9(15, 0), End: t9(16, 0)},
	}
	got := busyFromEvents(events)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if !got[0].Start.Equal(t9(10, 0)) || !got[0].End.Equal(t9(12, 0)) {
		t.Fatalf("merged range wrong: %+v", got[0])
	}
}

func TestRangeOverlaps(t *testing.T) {
	a := rng(10, 0, 11, 0)
	if !a.Overlaps(rng(10, 30, 12, 0)) {
		t.Fatal("should overlap")
	}
	if a.Overlaps(rng(11, 0, 12, 0)) { // touching, not overlapping
		t.Fatal("adjacent ranges should not overlap")
	}
	if a.Overlaps(rng(11, 1, 12, 0)) {
		t.Fatal("should not overlap")
	}
}
