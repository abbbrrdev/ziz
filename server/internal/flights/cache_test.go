package flights

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeCounterProvider struct {
	calls  int
	offers []Offer
	err    error
}

func (f *fakeCounterProvider) PricesForDates(context.Context, Query) ([]Offer, error) {
	f.calls++
	return f.offers, f.err
}

func TestCachingProviderReusesResultWithinTTL(t *testing.T) {
	inner := &fakeCounterProvider{offers: []Offer{{Price: 10000}}}
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	c := NewCache(inner, func() time.Time { return now })
	q := Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-01"}

	if _, err := c.PricesForDates(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PricesForDates(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 1 {
		t.Fatalf("calls = %d, want 1 (second call should hit the cache)", inner.calls)
	}
}

func TestCachingProviderExpiresAfterTTL(t *testing.T) {
	inner := &fakeCounterProvider{offers: []Offer{{Price: 10000}}}
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	c := NewCache(inner, func() time.Time { return now })
	q := Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-01"}

	if _, err := c.PricesForDates(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	now = now.Add(CacheTTL + time.Minute)
	if _, err := c.PricesForDates(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 2 {
		t.Fatalf("calls = %d, want 2 (cache should have expired)", inner.calls)
	}
}

func TestCachingProviderDifferentQueryMisses(t *testing.T) {
	inner := &fakeCounterProvider{offers: []Offer{{Price: 10000}}}
	c := NewCache(inner, nil)
	ctx := context.Background()
	if _, err := c.PricesForDates(ctx, Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PricesForDates(ctx, Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-02"}); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 2 {
		t.Fatalf("calls = %d, want 2 (different dates must not share a cache entry)", inner.calls)
	}
}

func TestCachingProviderNeverCachesAnError(t *testing.T) {
	inner := &fakeCounterProvider{err: errors.New("временная ошибка")}
	c := NewCache(inner, nil)
	q := Query{Origin: "NQZ", Destination: "ALA", DepartureAt: "2026-12-01"}
	ctx := context.Background()
	if _, err := c.PricesForDates(ctx, q); err == nil {
		t.Fatal("want the error propagated")
	}
	if _, err := c.PricesForDates(ctx, q); err == nil {
		t.Fatal("want the error propagated again")
	}
	if inner.calls != 2 {
		t.Fatalf("calls = %d, want 2 (an error must never be cached)", inner.calls)
	}
}
