package watch

import (
	"testing"
	"time"
)

func mustParse(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestItemHashChangesWithPrice(t *testing.T) {
	a := Item{ID: "123", Price: 250000}
	b := Item{ID: "123", Price: 240000}
	if a.Hash() == b.Hash() {
		t.Fatal("same id, different price must hash differently — a price change is notification-worthy")
	}
	if a.Hash() != (Item{ID: "123", Price: 250000}).Hash() {
		t.Fatal("identical items must hash identically")
	}
}

func TestItemHashFallsBackToURLWithoutID(t *testing.T) {
	a := Item{URL: "https://example.test/a", Price: 100}
	b := Item{URL: "https://example.test/b", Price: 100}
	if a.Hash() == b.Hash() {
		t.Fatal("different URLs with no id must not collide")
	}
}

func TestWatchValidate(t *testing.T) {
	ok := Watch{Query: "2 комнаты в Есиле", URL: "https://example.test/feed.xml"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid watch rejected: %v", err)
	}
	if err := (Watch{URL: "https://example.test/feed.xml"}).Validate(); err != ErrEmptyQuery {
		t.Fatalf("empty query: err = %v, want ErrEmptyQuery", err)
	}
	if err := (Watch{Query: "x", URL: "http://example.test"}).Validate(); err != ErrBadURL {
		t.Fatalf("non-https url: err = %v, want ErrBadURL", err)
	}
	if err := (Watch{Query: "x", URL: "https://example.test", PriceMin: 100, PriceMax: 50}).Validate(); err == nil {
		t.Fatal("min > max must be rejected")
	}
}

func TestMatchHardPriceBounds(t *testing.T) {
	w := Watch{PriceMax: 250000, PriceMin: 100000}
	if !w.MatchHard(Item{Price: 200000}) {
		t.Fatal("within bounds must match")
	}
	if w.MatchHard(Item{Price: 300000}) {
		t.Fatal("above max must not match")
	}
	if w.MatchHard(Item{Price: 50000}) {
		t.Fatal("below min must not match")
	}
	if !w.MatchHard(Item{Price: 0}) {
		t.Fatal("unknown price (0) must always pass — nothing to compare")
	}
}

func TestWatchActiveRespectsExpiry(t *testing.T) {
	now := mustParse(t, "2026-11-14T12:00:00Z")
	w := Watch{Enabled: true, ExpiresAt: now.Add(-time.Hour)}
	if w.Active(now) {
		t.Fatal("past expiry must not be active")
	}
	w.ExpiresAt = now.Add(time.Hour)
	if !w.Active(now) {
		t.Fatal("before expiry must be active")
	}
	w.Enabled = false
	if w.Active(now) {
		t.Fatal("disabled must never be active regardless of expiry")
	}
}

// TestIsThresholdWatchGeneralizedPastNBK is задача 47: a second threshold
// source (flights) must get the same crossing-only behaviour as NBK rates,
// without hardcoding its source name.
func TestIsThresholdWatchGeneralizedPastNBK(t *testing.T) {
	if (Watch{Source: SourceFlights, Threshold: 20000, ThresholdDirection: "below"}).IsThresholdWatch() != true {
		t.Fatal("a flights watch with a threshold must be treated as a threshold watch")
	}
	if (Watch{Source: "feed"}).IsThresholdWatch() {
		t.Fatal("an ordinary feed watch (no threshold set) must not be a threshold watch")
	}
	if (Watch{Source: SourceFlights}).IsThresholdWatch() {
		t.Fatal("Threshold==0 must never count as a threshold watch, regardless of source")
	}
}

func TestValidateFlightsWatch(t *testing.T) {
	base := Watch{Query: "NQZ-ALA", URL: "https://aviasales.kz/search/x", Source: SourceFlights}
	if err := base.Validate(); err == nil {
		t.Fatal("want an error: no threshold/direction/params")
	}
	base.Threshold, base.ThresholdDirection = 20000, "above"
	if err := base.Validate(); err == nil {
		t.Fatal("want an error: flights watches only support 'below'")
	}
	base.ThresholdDirection = "below"
	if err := base.Validate(); err == nil {
		t.Fatal("want an error: Params required")
	}
	base.Params = `{"origin":"NQZ","destination":"ALA"}`
	if err := base.Validate(); err != nil {
		t.Fatalf("valid flights watch rejected: %v", err)
	}
}

func TestThresholdMatchesUsesStrictBoundary(t *testing.T) {
	w := Watch{Source: SourceNBKRates, Threshold: 520, ThresholdDirection: "above"}
	if w.ThresholdMatches(520) || !w.ThresholdMatches(520.01) {
		t.Fatal("above threshold must be strict")
	}
	w.ThresholdDirection = "below"
	if w.ThresholdMatches(520) || !w.ThresholdMatches(519.99) {
		t.Fatal("below threshold must be strict")
	}
}
