package group

import "errors"

// ForgetMeetupPollData removes owned meetup polls and a person's votes from
// all other meetup polls; it leaves unrelated group polls intact.
func (s *Store) ForgetMeetupPollData(owner string, pollOwners map[string]bool) (int, error) {
	if owner == "" {
		return 0, errors.New("empty owner")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := append([]Poll(nil), s.disk.Polls...)
	count := 0
	out := make([]Poll, 0, len(before))
	for _, p := range before {
		owned, part := pollOwners[p.ID]
		if !part {
			out = append(out, p)
			continue
		}
		if owned {
			count++
			continue
		}
		p = clonePoll(p)
		if _, ok := p.Votes[owner]; ok {
			delete(p.Votes, owner)
			count++
		}
		out = append(out, p)
	}
	s.disk.Polls = out
	if err := s.saveLocked(); err != nil {
		s.disk.Polls = before
		return 0, err
	}
	return count, nil
}
