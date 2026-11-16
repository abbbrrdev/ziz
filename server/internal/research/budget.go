package research

import "sync"

// budget enforces задача 34's two shared limits (≤40 searches, ≤25 pages)
// across every subquestion running concurrently — a single mutex-guarded
// counter pair, not per-subquestion quotas, so one subquestion with little
// to find doesn't starve another that needs more.
type budget struct {
	mu                    sync.Mutex
	searches, pages       int
	maxSearches, maxPages int
}

func newBudget(maxSearches, maxPages int) *budget {
	return &budget{maxSearches: maxSearches, maxPages: maxPages}
}

// useSearch reports whether one more search is allowed, consuming it if so.
func (b *budget) useSearch() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.searches >= b.maxSearches {
		return false
	}
	b.searches++
	return true
}

// usePage reports whether one more page fetch is allowed, consuming it if so.
func (b *budget) usePage() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pages >= b.maxPages {
		return false
	}
	b.pages++
	return true
}

func (b *budget) counts() (searches, pages int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.searches, b.pages
}
