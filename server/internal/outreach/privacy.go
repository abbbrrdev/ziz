package outreach

import "slices"

func (s *Service) All(owner string) []Thread {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Thread{}
	for _, t := range s.threads {
		if t.Owner == owner {
			out = append(out, *t)
		}
	}
	return out
}

func (s *Service) DeleteAll(owner string) (int, error) {
	if s == nil {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.threads)
	s.threads = slices.DeleteFunc(s.threads, func(t *Thread) bool { return t.Owner == owner })
	n := before - len(s.threads)
	if n == 0 {
		return 0, nil
	}
	return n, s.save()
}
