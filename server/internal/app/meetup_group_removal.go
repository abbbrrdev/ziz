package app

import (
	"context"
	"errors"
	"strings"
	"time"
)

// forgetGroup removes only this group's meetup records and attached polls.
func (m *meetupManager) forgetGroup(group string) error {
	if m == nil || m.store == nil || m.groups == nil || m.groups.store == nil || group == "" {
		return errors.New("meetup group cleanup unavailable")
	}
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	if err := m.store.MarkGroupDeleted(group); err != nil {
		return err
	}
	ctx := context.Background()
	if m.groups.d != nil && m.groups.d.ctx != nil {
		ctx = m.groups.d.ctx
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	polls := make(map[string]bool)
	for _, meeting := range m.store.List() {
		if meeting.GroupID != group {
			continue
		}
		m.cancelCall(meeting.ID)
		if err := m.removeAllCalendars(ctx, meeting); err != nil {
			if m.a != nil && m.a.log != nil {
				m.a.log.Warn("meetup: group calendar cleanup failed")
			}
			return err
		}
		for _, binding := range []string{meeting.PollID, meeting.RSVPPollID} {
			_, id, ok := strings.Cut(binding, ":")
			if ok && id != "" {
				polls[id] = true
			}
		}
	}
	if m.a.pending != nil {
		batches := m.a.pending.MeetupGroupBatches(group)
		if len(batches) > 0 && m.a.actions == nil {
			return errors.New("action store unavailable")
		}
		for _, batch := range batches {
			if err := m.a.actions.DeleteBatch(batch); err != nil {
				return err
			}
		}
		if _, err := m.a.pending.ForgetMeetupGroup(group); err != nil {
			return err
		}
	}
	if m.a.actions != nil {
		if _, err := m.a.actions.DeleteOwner(group); err != nil {
			return err
		}
	}
	if _, err := m.groups.store.ForgetMeetupPollData(group, polls); err != nil {
		return err
	}
	_, err := m.store.DeleteGroup(group)
	return err
}
