package people

import "slices"

// DeleteAll removes a person's contacts and the marker preventing a later
// Google birthday import prompt from being treated as already completed.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.People)
	s.disk.People = slices.DeleteFunc(s.disk.People, func(r record) bool { return r.Owner == owner })
	n := before - len(s.disk.People)
	if _, ok := s.disk.GoogleImports[owner]; ok {
		delete(s.disk.GoogleImports, owner)
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
