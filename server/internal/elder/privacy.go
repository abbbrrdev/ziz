package elder

import "slices"

// ForgetHelper removes one person's helper relationship. An elder profile is
// retained only when another helper still has access; otherwise it belongs to
// nobody and is removed with its reminders.
func (s *Store) ForgetHelper(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	kept := s.disk.Elders[:0]
	for _, row := range s.disk.Elders {
		before := len(row.Helpers)
		row.Helpers = slices.DeleteFunc(row.Helpers, func(h Helper) bool { return h.Handle == handle })
		n += before - len(row.Helpers)
		if len(row.Helpers) == 0 {
			n++
			continue
		}
		kept = append(kept, row)
	}
	if n == 0 {
		return 0, nil
	}
	s.disk.Elders = kept
	return n, s.saveLocked()
}
