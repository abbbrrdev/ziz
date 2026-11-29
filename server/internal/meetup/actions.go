package meetup

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// BindPoll links the current poll to this meeting; only the organizer may change it.
func (s *Store) BindPoll(group, id, actor, channel, pollID string) error {
	if channel == "" || pollID == "" {
		return errors.New("missing poll identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.Organizer != actor {
		return ErrOrganizer
	}
	if m.Closed || m.Cancelled {
		return ErrClosed
	}
	if m.PollID != "" {
		return errors.New("poll already bound")
	}
	m.PollID = channel + ":" + pollID
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// FindPoll resolves an observed platform poll to its matching group meeting.
func (s *Store) FindPoll(group, channel, pollID string) (Meeting, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if group == "" || channel == "" || pollID == "" {
		return Meeting{}, false
	}
	for _, m := range s.data.Meetings {
		if m.GroupID == group && m.PollID == channel+":"+pollID && !m.Cancelled {
			return clone(m), true
		}
	}
	return Meeting{}, false
}

// Vote records one user's chosen slot and supports changing their vote.
func (s *Store) Vote(group, id, person, slotID string, now time.Time) error {
	if strings.TrimSpace(person) == "" || now.IsZero() {
		return errors.New("invalid voter")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.Closed || m.Cancelled || !now.Before(m.Deadline) {
		return ErrClosed
	}
	valid := false
	for _, slot := range m.Slots {
		if slot.ID == slotID {
			valid = true
			break
		}
	}
	if !valid {
		return errors.New("invalid slot")
	}
	m.Votes[person] = slotID
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// RemoveVote withdraws the caller's own vote while the poll is open.
func (s *Store) RemoveVote(group, id, person string, now time.Time) error {
	if strings.TrimSpace(person) == "" || now.IsZero() {
		return errors.New("invalid voter")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.Closed || m.Cancelled || !now.Before(m.Deadline) {
		return ErrClosed
	}
	delete(m.Votes, person)
	delete(m.VoterNames, person)
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// Result computes the winning slot. Ties are resolved by original slot order.
type Result struct {
	Slot   Slot
	Counts map[string]int
	Going  []string
}

func tally(m Meeting) Result {
	r := Result{Counts: map[string]int{}}
	for _, slot := range m.Slots {
		r.Counts[slot.ID] = 0
	}
	for _, slot := range m.Votes {
		if _, ok := r.Counts[slot]; ok {
			r.Counts[slot]++
		}
	}
	best := 0
	for _, slot := range m.Slots {
		if r.Counts[slot.ID] > best {
			best = r.Counts[slot.ID]
			r.Slot = slot
		}
	}
	for voter, slot := range m.Votes {
		if r.Slot.ID != "" && slot == r.Slot.ID {
			r.Going = append(r.Going, voter)
		}
	}
	sort.Strings(r.Going)
	return r
}

// Close finalizes only after the deadline, without contacting anyone.
func (s *Store) Close(group, id string, now time.Time) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return Result{}, err
	}
	if m.Cancelled {
		return Result{}, ErrClosed
	}
	if now.IsZero() || now.Before(m.Deadline) {
		return Result{}, ErrDeadline
	}
	if m.Closed {
		r := tally(m)
		r.Slot = Slot{}
		r.Going = nil
		for _, slot := range m.Slots {
			if slot.ID == m.ChosenSlot {
				r.Slot = slot
				break
			}
		}
		for voter, slot := range m.Votes {
			if r.Slot.ID != "" && slot == r.Slot.ID {
				r.Going = append(r.Going, voter)
			}
		}
		sort.Strings(r.Going)
		return r, nil
	}
	r := tally(m)
	m.Closed = true
	m.ChosenSlot = r.Slot.ID
	err = s.mutate(func() error { s.data.Meetings[id] = m; return nil })
	return r, err
}

// ClaimReminder atomically consumes the one reminder and the group cooldown.
// Only known participants who have not voted are returned. A nil participant
// roster yields an empty slice and allows a generic non-mention reminder.
func (s *Store) ClaimReminder(group, id string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return nil, err
	}
	if now.IsZero() || m.Closed || m.Cancelled || m.ReminderSent || !now.Before(m.Deadline) {
		return nil, ErrReminder
	}
	last := s.data.LastGroupReminder[group]
	if !last.IsZero() && now.Before(last.Add(6*time.Hour)) {
		return nil, ErrReminder
	}
	seen := map[string]bool{}
	recipients := []string{}
	for _, person := range m.Participants {
		if person != "" && !seen[person] {
			seen[person] = true
			if _, voted := m.Votes[person]; !voted {
				recipients = append(recipients, person)
			}
		}
	}
	if len(recipients) == 0 && len(m.Participants) > 0 {
		return nil, ErrReminder
	}
	sort.Strings(recipients)
	m.ReminderSent = true
	err = s.mutate(func() error { s.data.Meetings[id] = m; s.data.LastGroupReminder[group] = now.UTC(); return nil })
	return recipients, err
}

// Cancel authorizes the organizer only, scoped to the matching group.
func (s *Store) Cancel(group, id, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if actor == "" || m.Organizer != actor {
		return ErrOrganizer
	}
	if m.Cancelled {
		return ErrClosed
	}
	m.Cancelled = true
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// Reschedule starts a new vote, invalidating previous votes and poll bindings.
func (s *Store) Reschedule(group, id, actor string, slots []Slot, now time.Time) error {
	deadline, err := Deadline(now, slots)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if actor == "" || m.Organizer != actor {
		return ErrOrganizer
	}
	if m.Cancelled {
		return ErrClosed
	}
	m.Slots = append([]Slot(nil), slots...)
	m.CreatedAt = now.UTC()
	m.Deadline = deadline
	m.Votes = map[string]string{}
	m.VoterNames = nil
	m.RSVPPollID = ""
	m.Attendance = nil
	m.CalendarAttempted = nil
	m.CalendarEvents = nil
	m.Closed = false
	m.ChosenSlot = ""
	m.Venues = nil
	m.SelectedVenue = ""
	m.PollID = ""
	m.ReminderSent = false
	m.EventThreeSent = false
	m.EventHalfSent = false
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// DeleteGroup removes meetings and cooldown for a deleted group.
func (s *Store) DeleteGroup(group string) (int, error) {
	if group == "" {
		return 0, errors.New("empty group")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	err := s.mutate(func() error {
		for id, m := range s.data.Meetings {
			if m.GroupID == group {
				delete(s.data.Meetings, id)
				count++
			}
		}
		delete(s.data.LastGroupReminder, group)
		delete(s.data.DeletedGroups, group)
		return nil
	})
	return count, err
}

// DeleteOwner removes meetings they organized, and their votes and participant references elsewhere.
func (s *Store) DeleteOwner(owner string) (int, error) {
	if owner == "" {
		return 0, errors.New("empty owner")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	err := s.mutate(func() error {
		for id, m := range s.data.Meetings {
			if m.Organizer == owner {
				delete(s.data.Meetings, id)
				count++
				continue
			}
			changed := false
			if _, ok := m.CalendarEvents[owner]; ok {
				delete(m.CalendarEvents, owner)
				changed = true
			}
			if _, ok := m.Attendance[owner]; ok {
				delete(m.Attendance, owner)
				changed = true
			}
			if _, ok := m.CalendarAttempted[owner]; ok {
				delete(m.CalendarAttempted, owner)
				changed = true
			}
			if _, ok := m.VoterNames[owner]; ok {
				delete(m.VoterNames, owner)
				changed = true
			}
			if _, ok := m.Votes[owner]; ok {
				delete(m.Votes, owner)
				changed = true
			}
			p := make([]string, 0, len(m.Participants))
			for _, v := range m.Participants {
				if v == owner {
					changed = true
				} else {
					p = append(p, v)
				}
			}
			if changed {
				m.Participants = p
				s.data.Meetings[id] = m
				count++
			}
		}
		return nil
	})
	return count, err
}
