package flights

import (
	"context"
	"sync"
	"time"
)

// CacheTTL is задача 47's "кэш ответов провайдера 30 минут по одинаковому
// запросу" — identical Query within this window reuses the same result
// instead of billing/calling the provider again.
const CacheTTL = 30 * time.Minute

type cacheEntry struct {
	offers []Offer
	at     time.Time
}

// CachingProvider wraps a Provider with an in-memory, per-Query TTL cache.
// It never persists to disk — a cached price is only ever as fresh as the
// process's own uptime, which matches "кэш Aviasales" already being a
// cache one layer up.
type CachingProvider struct {
	next Provider
	ttl  time.Duration
	now  func() time.Time

	mu      sync.Mutex
	entries map[string]cacheEntry
}

// NewCache wraps next with a CacheTTL cache. now defaults to time.Now when
// nil (tests inject a fixed clock).
func NewCache(next Provider, now func() time.Time) *CachingProvider {
	if now == nil {
		now = time.Now
	}
	return &CachingProvider{next: next, ttl: CacheTTL, now: now, entries: map[string]cacheEntry{}}
}

func (c *CachingProvider) PricesForDates(ctx context.Context, q Query) ([]Offer, error) {
	key := cacheKey(q)
	now := c.now()

	c.mu.Lock()
	if e, ok := c.entries[key]; ok && now.Sub(e.at) < c.ttl {
		c.mu.Unlock()
		return e.offers, nil
	}
	c.mu.Unlock()

	offers, err := c.next.PricesForDates(ctx, q)
	if err != nil {
		return nil, err // never cache a failed call — a transient error shouldn't stick for 30 minutes
	}

	c.mu.Lock()
	c.entries[key] = cacheEntry{offers: offers, at: now}
	c.mu.Unlock()
	return offers, nil
}

func cacheKey(q Query) string {
	one := "0"
	if q.OneWay {
		one = "1"
	}
	direct := "0"
	if q.DirectOnly {
		direct = "1"
	}
	return q.Origin + "|" + q.Destination + "|" + q.DepartureAt + "|" + q.ReturnAt + "|" + one + "|" + direct + "|" + q.Currency
}
