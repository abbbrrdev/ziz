package group

import (
	"errors"
	"time"
)

// ReserveScheduledReminder atomically claims a daily slot before sending. This
// gives at-most-once delivery even across restarts and concurrent schedulers.
func (s *Store) ReserveScheduledReminder(groupID, id string, now time.Time) (Collection, []Author, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed || !c.Reminders || c.RecipientID == "" || c.ReminderCount >= 3 || (!c.LastReminderAt.IsZero() && now.Sub(c.LastReminderAt) < 24*time.Hour) {
			return Collection{}, nil, nil
		}
		var members []Author
		for _, p := range c.Participants {
			if !p.Paid && p.AuthorID != "" && p.AuthorID != c.RecipientID {
				members = append(members, Author{ID: p.AuthorID, Name: p.Name})
			}
		}
		if len(members) == 0 {
			return Collection{}, nil, nil
		}
		old := cloneCollection(*c)
		c.ReminderCount++
		c.LastReminderAt = now
		if err := s.saveLocked(); err != nil {
			*c = old
			return Collection{}, nil, err
		}
		return cloneCollection(*c), members, nil
	}
	return Collection{}, nil, errors.New("сбор не найден")
}

func (s *Store) DisableCollectionReminders(groupID, creator string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Collections) - 1; i >= 0; i-- {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.Closed {
			continue
		}
		if c.CreatorID != creator {
			return false, errors.New("только создатель может выключить напоминания")
		}
		if !c.Reminders {
			return false, nil
		}
		c.Reminders = false
		if err := s.saveLocked(); err != nil {
			c.Reminders = true
			return false, err
		}
		return true, nil
	}
	return false, errors.New("сбор не найден")
}
