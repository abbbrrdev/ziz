package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/meetup"
)

type meetupBooking struct {
	GroupID   string       `json:"group_id"`
	MeetingID string       `json:"meeting_id"`
	VenueID   string       `json:"venue_id"`
	Venue     meetup.Venue `json:"venue"`
	StartsAt  time.Time    `json:"starts_at"`
	Activity  string       `json:"activity"`
	People    int          `json:"people"`
	Budget    int64        `json:"budget"`
}

// ProposeBooking uses the existing pending gate. A group decision never starts
// a live call: the generic live-call transport currently only books tables.
func (m *meetupManager) ProposeBooking(ctx context.Context, msg group.Message, id string) error {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	meeting, ok := m.store.Get(msg.GroupID, id)
	if !ok {
		return meetup.ErrNotFound
	}
	if meeting.Organizer != msg.Author.ID {
		return meetup.ErrOrganizer
	}
	if meeting.Cancelled || !meeting.Closed || meeting.SelectedVenue == "" {
		return meetup.ErrClosed
	}
	if m.a.confirm == nil {
		return errors.New("confirmation unavailable")
	}
	var venue meetup.Venue
	for _, v := range meeting.Venues {
		if v.ID == meeting.SelectedVenue {
			venue = v
			break
		}
	}
	if venue.ID == "" || (venue.Phone == "" && venue.URL == "") {
		return errors.New("venue contact is unavailable")
	}
	var at time.Time
	for _, s := range meeting.Slots {
		if s.ID == meeting.ChosenSlot {
			at = s.StartsAt
			break
		}
	}
	if !at.After(m.a.now()) {
		return errors.New("meeting time has passed")
	}
	people := 0
	for _, going := range meeting.Attendance {
		if going {
			people++
		}
	}
	if people == 0 {
		return errors.New("no participants confirmed")
	}
	contact := venue.Phone
	if contact == "" {
		contact = venue.URL
	}
	lang := m.a.userLang(msg.Author.ID)
	title := i18n.T(lang, "meetup.manual_confirm", venue.Name, contact, meeting.Activity, at.In(m.a.cfg.Location).Format("2006-01-02 15:04"), people, meeting.Budget)
	if len([]rune(title)) > 150 {
		return errors.New("booking details too long for confirmation")
	}
	raw, err := json.Marshal(meetupBooking{GroupID: msg.GroupID, MeetingID: id, VenueID: venue.ID, Venue: venue, StartsAt: at, Activity: meeting.Activity, People: people, Budget: meeting.Budget})
	if err != nil {
		return err
	}
	return m.a.confirm.Propose(ctx, msg.Author.ID, nil, "meetup_booking", title, msg.GroupID, raw)
}

func (m *meetupManager) confirmedBooking(ctx context.Context, owner string, raw json.RawMessage) string {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	var request meetupBooking
	if json.Unmarshal(raw, &request) != nil {
		return "[meetup booking failed]"
	}
	meeting, ok := m.store.Get(request.GroupID, request.MeetingID)
	if !ok || meeting.Organizer != owner || meeting.Cancelled || !meeting.Closed || meeting.SelectedVenue != request.VenueID {
		return "[meetup booking expired]"
	}
	var venue meetup.Venue
	for _, v := range meeting.Venues {
		if v.ID == request.VenueID {
			venue = v
			break
		}
	}
	var at time.Time
	for _, s := range meeting.Slots {
		if s.ID == meeting.ChosenSlot {
			at = s.StartsAt
			break
		}
	}
	people := 0
	for _, going := range meeting.Attendance {
		if going {
			people++
		}
	}
	if venue != request.Venue || !at.Equal(request.StartsAt) || meeting.Activity != request.Activity || people != request.People || meeting.Budget != request.Budget {
		return "[meetup booking expired]"
	}
	if venue.ID == "" || !at.After(m.a.now()) || people == 0 {
		return "[meetup booking expired]"
	}
	contact := venue.Phone
	if contact == "" {
		contact = venue.URL
	}
	lang := m.a.userLang(owner)
	text := i18n.T(lang, "meetup.manual_details", venue.Name, contact, meeting.Activity, at.In(m.a.cfg.Location).Format("02.01.2006 15:04"), people, meeting.Budget)
	if m.groups == nil || m.groups.d == nil {
		return "[meetup booking delivery unavailable]"
	}
	if err := m.groups.d.out.Send(ctx, owner, text); err != nil {
		return "[meetup booking delivery failed]"
	}
	return "[internal note — booking details delivered; no booking or call has been made]"
}
