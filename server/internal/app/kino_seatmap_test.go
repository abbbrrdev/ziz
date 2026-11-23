package app

import (
	"testing"
	"time"

	"github.com/rauan/ziz/internal/kino"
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
