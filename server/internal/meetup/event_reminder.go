package meetup

import (
	"errors"
	"time"
)

// ClaimEventReminder marks one due event reminder before delivery, preventing
// a restart or concurrent tick from duplicating the message.
func (s *Store) ClaimEventReminder(group, id string, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return 0, err
	}
	if now.IsZero() || !m.Closed || m.Cancelled || m.SelectedVenue == "" {
		return 0, ErrReminder
	}
	var start time.Time
	for _, slot := range m.Slots {
		if slot.ID == m.ChosenSlot {
			start = slot.StartsAt
			break
		}
	}
	if start.IsZero() || !now.Before(start) {
		return 0, ErrReminder
	}
	minutes := 0
	if !now.Before(start.Add(-30*time.Minute)) && !m.EventHalfSent {
		m.EventHalfSent = true
		minutes = 30
	} else if !now.Before(start.Add(-3*time.Hour)) && now.Before(start.Add(-30*time.Minute)) && !m.EventThreeSent {
		m.EventThreeSent = true
		minutes = 180
	}
	if minutes == 0 {
		return 0, ErrReminder
	}
	err = s.mutate(func() error { s.data.Meetings[id] = m; return nil })
	if err != nil {
		return 0, errors.Join(ErrReminder, err)
	}
	return minutes, nil
}
