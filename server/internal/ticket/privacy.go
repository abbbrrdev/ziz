package ticket

import "slices"

func (s *Store) All(owner string) []Ticket {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Ticket{}
	for _, t := range s.tickets {
		if t.Owner == owner {
			out = append(out, copyTicket(t))
		}
	}
	return out
}

func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.tickets)
	s.tickets = slices.DeleteFunc(s.tickets, func(t Ticket) bool { return t.Owner == owner })
	n := before - len(s.tickets)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
