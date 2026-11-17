package task

import "slices"

func (s *Store) All(owner string) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Task, 0)
	for _, t := range s.tasks {
		if t.Owner == owner {
			copy := *t
			copy.Plan = slices.Clone(t.Plan)
			copy.Notes = slices.Clone(t.Notes)
			copy.Links = slices.Clone(t.Links)
			out = append(out, copy)
		}
	}
	return out
}

// DeleteAll drops active and archived tasks, preventing scheduler work after
// the owner asked to erase their data.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.tasks)
	s.tasks = slices.DeleteFunc(s.tasks, func(t *Task) bool { return t.Owner == owner })
	n := before - len(s.tasks)
	if n == 0 {
		return 0, nil
	}
	return n, s.save()
}
