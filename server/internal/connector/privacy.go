package connector

import "slices"

// DeleteAll removes every encrypted connector credential for the owner.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.rows)
	s.rows = slices.DeleteFunc(s.rows, func(x Connector) bool { return x.Owner == owner })
	n := before - len(s.rows)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
