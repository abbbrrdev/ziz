package watch

// DeleteAll cancels and erases every watch, including inactive history, for
// one owner so it cannot be resurrected after a data deletion.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, w := range s.disk.Watches {
		if w.Owner == owner {
			delete(s.disk.Watches, id)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}

// All returns active and inactive records for a data export.
func (s *Store) All(owner string) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Watch{}
	for _, w := range s.disk.Watches {
		if w.Owner == owner {
			out = append(out, *w)
		}
	}
	return out
}
