package flights

import "testing"

func TestBuildLinkRelativeWithoutMarker(t *testing.T) {
	got := BuildLink("/search/ALA1012NQZ1701?t=IB", "")
	want := "https://aviasales.kz/search/ALA1012NQZ1701?t=IB"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}

func TestBuildLinkAppendsMarker(t *testing.T) {
	got := BuildLink("/search/ALA1012NQZ1701?t=IB", "123456")
	want := "https://aviasales.kz/search/ALA1012NQZ1701?t=IB&marker=123456"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}

func TestBuildLinkNoQueryStringStillAppendsMarker(t *testing.T) {
	got := BuildLink("/search/ALA1012NQZ1701", "123456")
	want := "https://aviasales.kz/search/ALA1012NQZ1701?marker=123456"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}

func TestBuildLinkEmptyInput(t *testing.T) {
	if got := BuildLink("", "123456"); got != "" {
		t.Fatalf("got = %q, want empty", got)
	}
}

func TestBuildLinkAlreadyAbsolute(t *testing.T) {
	got := BuildLink("https://aviasales.com/search/X", "")
	if got != "https://aviasales.com/search/X" {
		t.Fatalf("got = %q", got)
	}
}

func TestSearchURLRoundTrip(t *testing.T) {
	got := SearchURL("NQZ", "ALA", "2026-12-05", "2026-12-12", "555")
	want := "https://aviasales.kz/search/NQZ0512ALA12121?marker=555"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}

func TestSearchURLOneWay(t *testing.T) {
	got := SearchURL("NQZ", "ALA", "2026-12-05", "", "")
	want := "https://aviasales.kz/search/NQZ0512ALA1"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}

func TestSearchURLMonthOnly(t *testing.T) {
	got := SearchURL("ALA", "IST", "2026-12", "", "")
	want := "https://aviasales.kz/search/ALA0112IST1"
	if got != want {
		t.Fatalf("got = %q, want %q", got, want)
	}
}
