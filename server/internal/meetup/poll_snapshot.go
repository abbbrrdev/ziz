package meetup

import (
	"errors"
	"time"
)

// CloseWithPollSnapshot makes the closed group poll the authoritative source
// of votes and rejects a stale poll after cancellation or rescheduling.
func (s *Store) CloseWithPollSnapshot(group, id, pollID string, votes map[string][]int, now time.Time) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return Result{}, err
	}
	if m.Cancelled || m.PollID == "" || m.PollID != pollID {
		return Result{}, ErrClosed
	}
	if now.IsZero() || now.Before(m.Deadline) {
		return Result{}, ErrDeadline
	}
	if m.Closed {
		return tally(m), nil
	}
	current := make(map[string]string, len(votes))
	for who, indices := range votes {
		if who == "" || len(indices) != 1 || indices[0] < 0 || indices[0] >= len(m.Slots) {
			return Result{}, errors.New("invalid poll vote")
		}
		current[who] = m.Slots[indices[0]].ID
	}
	m.Votes = current
	for who := range m.VoterNames {
		if _, ok := current[who]; !ok {
			delete(m.VoterNames, who)
		}
	}
	r := tally(m)
	m.Closed = true
	m.ChosenSlot = r.Slot.ID
	err = s.mutate(func() error { s.data.Meetings[id] = m; return nil })
	return r, err
}
