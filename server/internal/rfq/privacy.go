package rfq

import "slices"

func (s *Store) All(owner string) []RFQ {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []RFQ{}
	for _, r := range s.rfqs {
		if r.Owner == owner {
			out = append(out, clone(*r))
		}
	}
	return out
}

func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.rfqs)
	s.rfqs = slices.DeleteFunc(s.rfqs, func(r *RFQ) bool { return r.Owner == owner })
	n := before - len(s.rfqs)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
