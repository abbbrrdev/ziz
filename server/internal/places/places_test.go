package places

import "testing"

func TestMapURLUsesLonLatOrder(t *testing.T) {
	got := MapURL(51.1801, 71.446)
	want := "https://2gis.kz/geo/71.446,51.1801"
	if got != want {
		t.Fatalf("MapURL = %q, want %q", got, want)
	}
}
