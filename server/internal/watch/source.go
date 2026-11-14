package watch

import "context"

// Source fetches candidate items for one Watch. A call is a single HTTP
// round trip (plus, for a feed, following its own pagination link, if it
// has one) — never a live browser session: watchers run unattended, so
// there's no one to solve a CAPTCHA or log in if a site needs one.
type Source interface {
	Name() string
	Fetch(ctx context.Context, w Watch) ([]Item, error)
}

// Registry looks sources up by the name stored in Watch.Source.
type Registry map[string]Source

func (r Registry) Get(name string) (Source, bool) {
	s, ok := r[name]
	return s, ok
}
