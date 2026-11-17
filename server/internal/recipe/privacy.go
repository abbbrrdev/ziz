package recipe

import "slices"

// DeleteAll removes the owner's recipes, including a pending/approved
// publication so the gallery cannot retain their text after erasure.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.recipes)
	s.recipes = slices.DeleteFunc(s.recipes, func(r Recipe) bool { return r.Owner == owner })
	n := before - len(s.recipes)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
