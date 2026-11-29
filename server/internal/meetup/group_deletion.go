package meetup

import "errors"

// MarkGroupDeleted disables all actions before cleanup and records a durable
// retry marker if any later external calendar or disk deletion fails.
func (s *Store) MarkGroupDeleted(group string) error {
	if group == "" {
		return errors.New("empty group")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutate(func() error {
		if s.data.DeletedGroups == nil {
			s.data.DeletedGroups = map[string]bool{}
		}
		s.data.DeletedGroups[group] = true
		for id, m := range s.data.Meetings {
			if m.GroupID == group {
				m.Cancelled = true
				s.data.Meetings[id] = m
			}
		}
		return nil
	})
}
func (s *Store) DeletedGroups() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.data.DeletedGroups))
	for id := range s.data.DeletedGroups {
		out = append(out, id)
	}
	return out
}
