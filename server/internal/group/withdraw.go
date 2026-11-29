package group

import (
	"errors"
	"strings"
)

// WithdrawVote removes only the caller's own vote in an open poll.
func (s *Store) WithdrawVote(id, author string) (Poll, error) {
	if strings.TrimSpace(author) == "" {
		return Poll{}, errors.New("empty voter")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Polls {
		p := &s.disk.Polls[i]
		if p.ID != id {
			continue
		}
		if p.Closed {
			return Poll{}, errors.New("poll closed")
		}
		old, exists := p.Votes[author]
		delete(p.Votes, author)
		if err := s.saveLocked(); err != nil {
			if exists {
				p.Votes[author] = old
			}
			return Poll{}, err
		}
		return clonePoll(*p), nil
	}
	return Poll{}, errors.New("poll not found")
}
