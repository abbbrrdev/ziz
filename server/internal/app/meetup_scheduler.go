package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/meetup"
)

// tick advances durable state; it never sends direct messages.
func (m *meetupManager) tick(ctx context.Context, now time.Time) {
	if m.groups == nil {
		return
	}
	for _, groupID := range m.store.DeletedGroups() {
		if err := m.forgetGroup(groupID); err != nil {
			m.a.log.Warn("meetup: retry group cleanup")
		}
	}
	for _, snapshot := range m.store.List() {
		m.calendarMu.Lock()
		meeting, ok := m.store.Get(snapshot.GroupID, snapshot.ID)
		if ok {
			m.tickMeeting(ctx, now, meeting)
		}
		m.calendarMu.Unlock()
	}
}

func (m *meetupManager) tickMeeting(ctx context.Context, now time.Time, meeting meetup.Meeting) {
	if !m.a.cfg.Meetup || !m.a.skillGate(meeting.Organizer, "meetup") {
		return
	}
	if meeting.Cancelled || meeting.PollID == "" {
		return
	}
	channel, pollID, ok := strings.Cut(meeting.PollID, ":")
	if !ok {
		return
	}
	ch := m.groups.channel(channel)
	if ch == nil {
		return
	}
	msg := group.Message{Channel: channel, GroupID: meeting.GroupID, Author: group.Author{ID: meeting.Organizer}}
	lang := m.lang(meeting.GroupID, meeting.Organizer)
	if meeting.Closed {
		var starts time.Time
		for _, slot := range meeting.Slots {
			if slot.ID == meeting.ChosenSlot {
				starts = slot.StartsAt
				break
			}
		}
		if !starts.IsZero() && !now.Before(starts) && meeting.RSVPPollID != "" {
			rsvpChannel, rsvpID, ok := strings.Cut(meeting.RSVPPollID, ":")
			if ok && rsvpChannel == channel {
				if poll, ok := m.groups.store.Get(rsvpID); ok && !poll.Closed {
					_, _ = m.groups.ClosePoll(ctx, msg, rsvpID)
				}
			}
		}
		if minutes, err := m.store.ClaimEventReminder(meeting.GroupID, meeting.ID, now); err == nil {
			key := "meetup.event_three"
			if minutes == 30 {
				key = "meetup.event_half"
			}
			_ = m.groups.reply(ctx, ch, msg, i18n.T(lang, key), "")
		}
		return
	}
	if !now.Before(meeting.Deadline) {
		if _, err := m.groups.ClosePoll(ctx, msg, pollID); err != nil {
			return
		}
		poll, ok := m.groups.store.Get(pollID)
		if !ok {
			return
		}
		result, err := m.store.CloseWithPollSnapshot(meeting.GroupID, meeting.ID, meeting.PollID, poll.Votes, now)
		if err != nil {
			return
		}
		text := i18n.T(lang, "meetup.no_votes")
		if result.Slot.ID != "" {
			text = fmt.Sprintf("%s %s. %s", i18n.T(lang, "meetup.result"), result.Slot.StartsAt.In(m.a.cfg.Location).Format("02.01.2006 15:04"), i18n.T(lang, "meetup.going_count", len(result.Going)))
			var names []string
			settled, _ := m.store.Get(meeting.GroupID, meeting.ID)
			for _, author := range result.Going {
				if name := settled.VoterNames[author]; name != "" {
					names = append(names, name)
				}
			}
			if len(names) > 0 {
				text += " " + strings.Join(names, ", ")
			}
			text += "\n" + i18n.T(lang, "meetup.budget_notice", meeting.Budget)
		}
		_ = m.groups.reply(ctx, ch, msg, text, "")
		if result.Slot.ID != "" {
			searchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, err := m.findPlaces(searchCtx, msg, meeting.ID)
			cancel()
			if err != nil {
				_ = m.groups.reply(ctx, ch, msg, i18n.T(lang, "meetup.places_unavailable"), "")
			}
		}
		return
	}
	if now.Before(meeting.CreatedAt.Add(meeting.Deadline.Sub(meeting.CreatedAt) / 2)) {
		return
	}
	if _, err := m.store.ClaimReminder(meeting.GroupID, meeting.ID, now); err == nil {
		_ = m.groups.reply(ctx, ch, msg, i18n.T(lang, "meetup.reminder"), "")
	}
}
