package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/places"
)

type meetupBooking struct {
	GroupID   string            `json:"group_id"`
	MeetingID string            `json:"meeting_id"`
	VenueID   string            `json:"venue_id"`
	Venue     meetup.Venue      `json:"venue"`
	StartsAt  time.Time         `json:"starts_at"`
	Activity  string            `json:"activity"`
	People    int               `json:"people"`
	Budget    int64             `json:"budget"`
	Booking   livecalls.Booking `json:"booking,omitempty"`
	Live      bool              `json:"live,omitempty"`
}

// ProposeBooking uses a server-owned choice followed by the pending gate.
func (m *meetupManager) ProposeBooking(ctx context.Context, msg group.Message, id string, input agent.MeetupBookingRequest) error {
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
	if m.a.cfg.LiveCalls && m.bookingSelected[id] == "" {
		return m.showBookingChoice(ctx, msg, id, input)
	}
	request := meetupBooking{GroupID: msg.GroupID, MeetingID: id, VenueID: venue.ID, Venue: venue, StartsAt: at, Activity: meeting.Activity, People: people, Budget: meeting.Budget}
	if m.a.cfg.LiveCalls && m.bookingSelected[id] == "call" {
		if m.startCall == nil || m.callCtx == nil || places.Phone(venue.Phone) == "" {
			return errors.New("live call unavailable")
		}
		loc, err := time.LoadLocation("Asia/Almaty")
		if err != nil {
			return err
		}
		local := at.In(loc)
		request.Live = true
		request.Booking = livecalls.Booking{Kind: input.Kind, DurationMinutes: input.DurationMinutes, Name: input.Name, Date: local.Format("2006-01-02"), Time: local.Format("15:04"), People: people}
		if livecalls.BookingRequest("ru", request.Booking) == "" || input.Kind == "" {
			return errors.New("укажите имя, тип площадки и длительность от 30 до 480 минут")
		}
		title = fmt.Sprintf("Позвонить %s, %s: %s, %s, %d мин, %d чел., имя %s", venue.Name, places.Phone(venue.Phone), map[string]string{"court": "площадка", "field": "поле", "hall": "зал"}[input.Kind], local.Format("02.01.2006 15:04"), input.DurationMinutes, people, input.Name)
		if len([]rune(title)) > 150 {
			return errors.New("booking details too long for confirmation")
		}
	}
	delete(m.bookingSelected, id)
	raw, err := json.Marshal(request)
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
	if request.Live {
		if !m.a.cfg.LiveCalls || m.startCall == nil || m.callCtx == nil || request.Booking.Kind == "" || livecalls.BookingRequest("ru", request.Booking) == "" || places.Phone(venue.Phone) == "" {
			return "[meetup booking unavailable]"
		}
		if m.calls == nil {
			m.calls = make(map[string]*meetupCall)
		}
		if m.calls[request.MeetingID] != nil {
			return "[meetup booking already in progress]"
		}
		callCtx, cancel := context.WithCancel(m.callCtx)
		call := &meetupCall{cancel: cancel}
		m.calls[request.MeetingID] = call
		check := func() error {
			m.calendarMu.Lock()
			defer m.calendarMu.Unlock()
			current, ok := m.store.Get(request.GroupID, request.MeetingID)
			if !ok || current.Cancelled || !current.Closed || current.Organizer != owner || current.SelectedVenue != request.VenueID || current.Activity != request.Activity || current.Budget != request.Budget {
				return errors.New("встреча изменилась")
			}
			var v meetup.Venue
			for _, candidate := range current.Venues {
				if candidate.ID == request.VenueID {
					v = candidate
					break
				}
			}
			var start time.Time
			for _, slot := range current.Slots {
				if slot.ID == current.ChosenSlot {
					start = slot.StartsAt
					break
				}
			}
			count := 0
			for _, going := range current.Attendance {
				if going {
					count++
				}
			}
			if v != request.Venue || !start.Equal(request.StartsAt) || count != request.People || !start.After(m.a.now()) {
				return errors.New("встреча изменилась")
			}
			return nil
		}
		_, err := m.startCall(callCtx, owner, livecalls.CallRequest{Business: venue.Name, BusinessPhone: places.Phone(venue.Phone), Booking: request.Booking}, check, func() {
			m.calendarMu.Lock()
			defer m.calendarMu.Unlock()
			if m.calls[request.MeetingID] == call {
				delete(m.calls, request.MeetingID)
			}
			cancel()
		})
		if err != nil {
			cancel()
			delete(m.calls, request.MeetingID)
			return "[meetup booking call unavailable]"
		}
		return "[internal note — wait for the progress message]"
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
