package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/meetup"
)

// Caller holds calendarMu: a selected venue must not change during binding.
func (m *meetupManager) startAttendancePoll(ctx context.Context, groupID, id, organizer string) error {
	meeting, ok := m.store.Get(groupID, id)
	if !ok || meeting.Organizer != organizer {
		return meetup.ErrNotFound
	}
	channel, _, ok := strings.Cut(meeting.PollID, ":")
	if !ok || m.groups == nil {
		return errors.New("group channel unavailable")
	}
	msg := group.Message{GroupID: groupID, Channel: channel, Author: group.Author{ID: organizer}}
	lang := m.lang(groupID, organizer)
	poll, err := m.createPoll(ctx, msg, i18n.T(lang, "meetup.attendance_question"), []string{i18n.T(lang, "meetup.attendance_yes"), i18n.T(lang, "meetup.attendance_no")})
	if err != nil {
		return err
	}
	if err = m.store.BindRSVPPoll(groupID, id, organizer, poll.Channel, poll.ID); err != nil {
		_, _ = m.groups.ClosePoll(ctx, msg, poll.ID)
		return err
	}
	// Reconcile platform votes that arrived between sending and persisting the binding.
	if snapshot, ok := m.groups.store.Get(poll.ID); ok {
		for author, selection := range snapshot.Votes {
			_ = m.recordPollVoteLocked(snapshot, author, selection, m.a.now())
		}
	}
	return nil
}

func (m *meetupManager) addAttendanceCalendar(ctx context.Context, id, groupID, owner, pollID string) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	if ctx.Err() != nil || !m.a.cfg.Meetup || !m.a.skillGate(owner, "meetup") || m.a.calendar == nil || m.a.calendar.Local == nil {
		return
	}
	user, _, known := m.a.store.Personal(owner)
	if !known || len(user.History) == 0 {
		return
	}
	meeting, ok := m.store.Get(groupID, id)
	if !ok || meeting.RSVPPollID != pollID || !meeting.Attendance[owner] {
		return
	}
	var selected meetup.Venue
	for _, v := range meeting.Venues {
		if v.ID == meeting.SelectedVenue {
			selected = v
			break
		}
	}
	var start time.Time
	for _, slot := range meeting.Slots {
		if slot.ID == meeting.ChosenSlot {
			start = slot.StartsAt
			break
		}
	}
	if selected.ID == "" || !start.After(m.a.now()) {
		return
	}
	if err := m.store.ClaimCalendar(groupID, id, owner, m.a.now()); err != nil {
		return
	}
	provider, source := m.a.calendar.Provider(owner)
	event, err := provider.Create(ctx, calendar.Event{Title: meeting.Activity, Location: selected.Address, Start: start, End: start.Add(time.Hour), Notes: i18n.T(m.a.userLang(owner), "meetup.calendar_unbooked")})
	if err != nil {
		m.a.log.Warn("meetup: calendar create failed")
		return
	}
	if err = m.store.RecordCalendar(groupID, id, owner, pollID, meetup.CalendarRecord{ID: event.ID, Source: source}); err != nil {
		if deleteErr := provider.Delete(ctx, event.ID); deleteErr != nil {
			m.a.log.Warn("meetup: calendar rollback failed")
		}
		return
	}
	if m.groups != nil && m.groups.d != nil && m.groups.d.out != nil {
		_ = m.groups.d.out.Send(ctx, owner, i18n.T(m.a.userLang(owner), "meetup.calendar_added"))
	}
}

func (m *meetupManager) removeAttendanceCalendar(ctx context.Context, id, groupID, owner, pollID string) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	meeting, ok := m.store.Get(groupID, id)
	if !ok {
		return
	}
	if err := m.removeOneCalendar(ctx, meeting, owner, pollID); err != nil {
		m.a.log.Warn("meetup: calendar removal failed")
	}
}
func (m *meetupManager) removeAllCalendars(ctx context.Context, meeting meetup.Meeting) error {
	for owner := range meeting.CalendarEvents {
		if err := m.removeOneCalendar(ctx, meeting, owner, meeting.RSVPPollID); err != nil {
			return err
		}
	}
	return nil
}
func (m *meetupManager) removeOneCalendar(ctx context.Context, meeting meetup.Meeting, owner, pollID string) error {
	record, ok := meeting.CalendarEvents[owner]
	if !ok {
		return nil
	}
	if m.a.calendar == nil {
		return errors.New("calendar unavailable")
	}
	provider, source := m.a.calendar.Provider(owner)
	if source != record.Source {
		return errors.New("calendar source changed")
	}
	if err := provider.Delete(ctx, record.ID); err != nil && !errors.Is(err, calendar.ErrEventNotFound) {
		return err
	}
	return m.store.RemoveCalendar(meeting.GroupID, meeting.ID, owner, pollID)
}
