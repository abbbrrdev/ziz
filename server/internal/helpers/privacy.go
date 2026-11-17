package helpers

import "slices"

// DeleteAll removes all helpers and their journal entries for one owner.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.Helpers)
	s.disk.Helpers = slices.DeleteFunc(s.disk.Helpers, func(h Helper) bool { return h.Owner == owner })
	n := before - len(s.disk.Helpers)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
