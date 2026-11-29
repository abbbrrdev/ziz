package app

import (
	"context"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/rich"
)

type meetupBookingChoice struct {
	group, organizer, meeting, venue string
	input                            agent.MeetupBookingRequest
}

// Caller holds calendarMu. A batch binds both choices to the organizer and
// meeting; model arguments alone cannot select the live-call path.
func (m *meetupManager) showBookingChoice(ctx context.Context, msg group.Message, id string, input agent.MeetupBookingRequest) error {
	if m.a.confirm == nil || m.a.confirm.rich == nil {
		return errors.New("booking choices unavailable")
	}
	meeting, ok := m.store.Get(msg.GroupID, id)
	if !ok {
		return errors.New("meeting unavailable")
	}
	lang := m.a.userLang(msg.Author.ID)
	opts := rich.Options{Title: i18n.T(lang, "meetup.booking_choice"), Items: []rich.Option{
		{Title: i18n.T(lang, "meetup.booking_call"), Choice: "meetup_booking_choice:call"},
		{Title: i18n.T(lang, "meetup.booking_manual"), Choice: "meetup_booking_choice:manual"},
	}}
	batch, err := m.a.confirm.rich.showOptions(ctx, msg.GroupID, &msg, opts, "button_meetup_booking")
	if err != nil {
		return err
	}
	if batch.ID == "" {
		return errors.New("booking choices unavailable")
	}
	if m.bookingChoices == nil {
		m.bookingChoices = make(map[string]meetupBookingChoice)
	}
	for old, choice := range m.bookingChoices {
		if choice.meeting == id {
			delete(m.bookingChoices, old)
		}
	}
	m.bookingChoices[batch.ID] = meetupBookingChoice{msg.GroupID, msg.Author.ID, id, meeting.SelectedVenue, input}
	return nil
}

func (m *meetupManager) bookingChoiceAction(ctx context.Context, act action.Action) (string, bool) {
	if !strings.HasPrefix(act.Payload, "meetup_booking_choice:") {
		return "", false
	}
	mode := strings.TrimPrefix(act.Payload, "meetup_booking_choice:")
	m.calendarMu.Lock()
	choice, ok := m.bookingChoices[act.BatchID]
	meeting, exists := m.store.Get(choice.group, choice.meeting)
	if !ok || (mode != "call" && mode != "manual") || act.Owner != choice.group || act.Group != choice.group || act.Author != choice.organizer || !exists || meeting.Organizer != choice.organizer || meeting.Cancelled || !meeting.Closed || meeting.SelectedVenue != choice.venue || !m.a.cfg.LiveCalls || !m.a.skillGate(act.Author, "meetup") {
		m.calendarMu.Unlock()
		return "[meetup booking choice expired]", true
	}
	for batch, previous := range m.bookingChoices {
		if previous.meeting == choice.meeting {
			delete(m.bookingChoices, batch)
		}
	}
	if m.bookingSelected == nil {
		m.bookingSelected = make(map[string]string)
	}
	m.bookingSelected[choice.meeting] = mode
	m.calendarMu.Unlock()
	msg := group.Message{GroupID: choice.group, Author: group.Author{ID: choice.organizer}}
	if mode == "call" && (choice.input.Kind == "" || choice.input.DurationMinutes == 0 || choice.input.Name == "") {
		return "[internal note — organizer selected call and book; ask for venue type, duration in minutes and booking name, then call meetup_propose_booking in this group]", true
	}
	if err := m.ProposeBooking(ctx, msg, choice.meeting, choice.input); err != nil {
		return "[meetup booking choice unavailable]", true
	}
	return "[internal note — confirmation shown to organizer; wait for explicit yes]", true
}
