package heroes

import "time"

type Pair struct {
	Viewer     string
	HeroID     string
	LastUserAt time.Time
}

func (s *Store) Pending(id string) (Hero, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || h.Hero.Visibility != "all" || h.Hero.PublicationStatus != "pending" {
		return Hero{}, false
	}
	return copyHero(h), true
}
func (s *Store) ClearHistory(viewer, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return ErrNotFound
	}
	d := s.clone()
	c := d.Conversations[viewer][id]
	c.Messages = nil
	if d.Conversations[viewer] == nil {
		d.Conversations[viewer] = map[string]conversation{}
	}
	d.Conversations[viewer][id] = c
	return s.commit(d)
}
func (s *Store) Popularity(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.d.Conversations {
		if len(m[id].Messages) > 0 {
			n++
		}
	}
	return n
}
func (s *Store) Candidates() []Pair {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Pair{}
	for viewer, m := range s.d.Conversations {
		for id, c := range m {
			h, ok := s.d.Heroes[id]
			if !ok || !visible(h, viewer) || !h.Hero.WritesFirst || c.Disabled {
				continue
			}
			var last time.Time
			for _, msg := range c.Messages {
				if msg.Role == "user" && msg.CreatedAt.After(last) {
					last = msg.CreatedAt
				}
			}
			if !last.IsZero() {
				out = append(out, Pair{viewer, id, last})
			}
		}
	}
	return out
}
