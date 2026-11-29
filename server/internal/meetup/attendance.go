package meetup

import (
	"errors"
	"strings"
	"time"
)

func cloneBools(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// BindRSVPPoll accepts only the organizer's server-created poll, after a
// time and venue have been selected. A subsequent binding is forbidden.
func (s *Store) BindRSVPPoll(group, id, actor, channel, pollID string) error {
	if strings.TrimSpace(channel) == "" || strings.TrimSpace(pollID) == "" {
		return errors.New("invalid RSVP poll")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if actor == "" || actor != m.Organizer {
		return ErrOrganizer
	}
	if m.Cancelled || !m.Closed || m.ChosenSlot == "" || m.SelectedVenue == "" {
		return ErrClosed
	}
	if m.RSVPPollID != "" {
		return errors.New("RSVP poll already bound")
	}
	m.RSVPPollID = channel + ":" + pollID
	m.Attendance = make(map[string]bool)
	m.CalendarAttempted = make(map[string]bool)
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// FindRSVPPoll returns only an active poll in its owning group.
func (s *Store) FindRSVPPoll(group, channel, pollID string) (Meeting, bool) {
	if group == "" || channel == "" || pollID == "" {
		return Meeting{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.data.Meetings {
		if m.GroupID == group && m.RSVPPollID == channel+":"+pollID && m.Closed && !m.Cancelled && m.SelectedVenue != "" {
			return clone(m), true
		}
	}
	return Meeting{}, false
}

func attendanceOpen(m Meeting, now time.Time) bool {
	if now.IsZero() || m.Cancelled || !m.Closed || m.RSVPPollID == "" || m.SelectedVenue == "" {
		return false
	}
	for _, slot := range m.Slots {
		if slot.ID == m.ChosenSlot {
			return slot.StartsAt.After(now)
		}
	}
	return false
}

// SetAttendance is called only with an authenticated platform poll author.
// Withdrawal changes the vote but never automatically deletes a calendar event.
func (s *Store) SetAttendance(group, id, person string, going bool, now time.Time) error {
	if strings.TrimSpace(person) == "" {
		return errors.New("invalid attendee")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if !attendanceOpen(m, now) {
		return ErrClosed
	}
	if m.Attendance == nil {
		m.Attendance = make(map[string]bool)
	}
	m.Attendance[person] = going
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// ClaimCalendar durably records one calendar creation attempt for an explicit
// affirmative RSVP. It deliberately never retries an ambiguous provider error.
func (s *Store) ClaimCalendar(group, id, person string, now time.Time) error {
	if strings.TrimSpace(person) == "" {
		return errors.New("invalid attendee")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if !attendanceOpen(m, now) {
		return ErrClosed
	}
	if !m.Attendance[person] {
		return errors.New("attendee has not opted in")
	}
	if m.CalendarAttempted[person] {
		return errors.New("calendar already attempted")
	}
	if m.CalendarAttempted == nil {
		m.CalendarAttempted = make(map[string]bool)
	}
	m.CalendarAttempted[person] = true
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// CalendarRecord identifies a provider event created after an affirmative RSVP.
type CalendarRecord struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

// RecordCalendar persists a created event only while its exact RSVP poll and
// affirmative vote remain current. If this fails, callers must delete the
// provider event they just created, including on cancellation or write error.
func (s *Store) RecordCalendar(group, id, person, pollID string, record CalendarRecord) error {
	if strings.TrimSpace(person) == "" || strings.TrimSpace(pollID) == "" || strings.TrimSpace(record.ID) == "" || len(record.ID) > 512 || strings.TrimSpace(record.Source) == "" || len(record.Source) > 32 {
		return errors.New("invalid calendar record")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.Cancelled || !m.Closed || m.SelectedVenue == "" || m.RSVPPollID != pollID {
		return ErrClosed
	}
	if !m.Attendance[person] || !m.CalendarAttempted[person] {
		return errors.New("calendar was not authorized")
	}
	if _, exists := m.CalendarEvents[person]; exists {
		return errors.New("calendar event already recorded")
	}
	if m.CalendarEvents == nil {
		m.CalendarEvents = make(map[string]CalendarRecord)
	}
	m.CalendarEvents[person] = record
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}

// RemoveCalendar forgets an event only after its provider confirmed deletion.
// It keeps CalendarAttempted to prevent an accidental second creation.
func (s *Store) RemoveCalendar(group, id, person, pollID string) error {
	if strings.TrimSpace(person) == "" || strings.TrimSpace(pollID) == "" {
		return errors.New("invalid calendar removal")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.RSVPPollID != pollID {
		return ErrClosed
	}
	if _, ok := m.CalendarEvents[person]; !ok {
		return errors.New("calendar record not found")
	}
	delete(m.CalendarEvents, person)
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}
