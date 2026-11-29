package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/places"
)

type meetupManager struct {
	calendarMu      sync.Mutex
	startCall       func(context.Context, string, livecalls.CallRequest, func() error, func()) (string, error)
	callCtx         context.Context
	calls           map[string]*meetupCall
	bookingChoices  map[string]meetupBookingChoice
	bookingSelected map[string]string
	finder          places.Finder
	a               *app
	store           *meetup.Store
	groups          *groupManager
}

func newMeetupManager(a *app, store *meetup.Store, groups *groupManager) *meetupManager {
	return &meetupManager{a: a, store: store, groups: groups}
}

var _ agent.MeetupActions = (*meetupManager)(nil)

func meetupSlotValues(values []string) ([]meetup.Slot, error) {
	slots := make([]meetup.Slot, len(values))
	seen := make(map[int64]bool, len(values))
	for i, value := range values {
		at, err := time.Parse(time.RFC3339, value)
		if err != nil || seen[at.Unix()] {
			return nil, errors.New("invalid or duplicate meetup slot")
		}
		seen[at.Unix()] = true
		slots[i] = meetup.Slot{ID: strconv.Itoa(i + 1), StartsAt: at}
	}
	return slots, nil
}

func (m *meetupManager) poll(ctx context.Context, msg group.Message, meeting meetup.Meeting) error {
	if m.groups == nil {
		return errors.New("group polling unavailable")
	}
	labels := make([]string, len(meeting.Slots))
	for i, slot := range meeting.Slots {
		labels[i] = slot.StartsAt.In(m.a.cfg.Location).Format("02.01.2006 15:04")
	}
	p, err := m.createPoll(ctx, msg, i18n.T(m.lang(msg.GroupID, msg.Author.ID), "meetup.poll_question"), labels)
	if err != nil {
		return fmt.Errorf("create meetup poll: %w", err)
	}
	if !m.a.now().Before(meeting.Deadline) {
		_, _ = m.groups.ClosePoll(ctx, msg, p.ID)
		return meetup.ErrDeadline
	}
	if err = m.store.BindPoll(msg.GroupID, meeting.ID, msg.Author.ID, p.Channel, p.ID); err != nil {
		_, _ = m.groups.ClosePoll(ctx, msg, p.ID)
		return fmt.Errorf("bind meetup poll: %w", err)
	}
	return nil
}

func (m *meetupManager) Create(ctx context.Context, msg group.Message, req agent.MeetupCreateRequest) (agent.MeetupResult, error) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	if m.store == nil || m.groups == nil || req.Budget == nil {
		return agent.MeetupResult{}, errors.New("meetup unavailable or incomplete")
	}
	slots, err := meetupSlotValues(req.Slots)
	if err != nil {
		return agent.MeetupResult{}, err
	}
	meeting, err := m.store.Create(meetup.Input{GroupID: msg.GroupID, Organizer: msg.Author.ID, Activity: req.Activity, District: req.District, Budget: *req.Budget, Slots: slots}, m.a.now())
	if err != nil {
		return agent.MeetupResult{}, err
	}
	if err = m.poll(ctx, msg, meeting); err != nil {
		if cancelErr := m.store.Cancel(msg.GroupID, meeting.ID, msg.Author.ID); cancelErr != nil {
			return agent.MeetupResult{}, errors.Join(err, cancelErr)
		}
		return agent.MeetupResult{}, err
	}
	return agent.MeetupResult{ID: meeting.ID, Status: "poll_open"}, nil
}

func (m *meetupManager) Cancel(ctx context.Context, msg group.Message, id string) (agent.MeetupResult, error) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	meeting, ok := m.store.Get(msg.GroupID, id)
	if !ok {
		return agent.MeetupResult{}, meetup.ErrNotFound
	}
	if meeting.Organizer != msg.Author.ID {
		return agent.MeetupResult{}, meetup.ErrOrganizer
	}
	if err := m.removeAllCalendars(ctx, meeting); err != nil {
		return agent.MeetupResult{}, err
	}
	if err := m.closePreviousPoll(ctx, msg, meeting); err != nil {
		return agent.MeetupResult{}, err
	}
	if err := m.store.Cancel(msg.GroupID, id, msg.Author.ID); err != nil {
		return agent.MeetupResult{}, err
	}
	m.cancelCall(id)
	return agent.MeetupResult{ID: id, Status: "cancelled"}, nil
}

func (m *meetupManager) Reschedule(ctx context.Context, msg group.Message, id string, values []string) (agent.MeetupResult, error) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	if m.groups == nil {
		return agent.MeetupResult{}, errors.New("group polling unavailable")
	}
	meeting, ok := m.store.Get(msg.GroupID, id)
	if !ok {
		return agent.MeetupResult{}, meetup.ErrNotFound
	}
	if meeting.Organizer != msg.Author.ID {
		return agent.MeetupResult{}, meetup.ErrOrganizer
	}
	slots, err := meetupSlotValues(values)
	if err != nil {
		return agent.MeetupResult{}, err
	}
	if _, err = meetup.Deadline(m.a.now(), slots); err != nil {
		return agent.MeetupResult{}, err
	}
	if err = m.removeAllCalendars(ctx, meeting); err != nil {
		return agent.MeetupResult{}, err
	}
	if err = m.closePreviousPoll(ctx, msg, meeting); err != nil {
		return agent.MeetupResult{}, err
	}
	if err = m.store.Reschedule(msg.GroupID, id, msg.Author.ID, slots, m.a.now()); err != nil {
		return agent.MeetupResult{}, err
	}
	m.cancelCall(id)
	meeting, ok = m.store.Get(msg.GroupID, id)
	if !ok {
		return agent.MeetupResult{}, meetup.ErrNotFound
	}
	if err = m.poll(ctx, msg, meeting); err != nil {
		return agent.MeetupResult{}, err
	}
	return agent.MeetupResult{ID: id, Status: "poll_open"}, nil
}

func (m *meetupManager) recordPollVote(p group.Poll, author string, selections []int, now time.Time) error {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	return m.recordPollVoteLocked(p, author, selections, now)
}

func (m *meetupManager) recordPollVoteLocked(p group.Poll, author string, selections []int, now time.Time) error {
	if meeting, ok := m.store.FindRSVPPoll(p.GroupID, p.Channel, p.ID); ok {
		if len(selections) > 1 || (len(selections) == 1 && (selections[0] < 0 || selections[0] > 1)) {
			return errors.New("invalid attendance vote")
		}
		going := len(selections) == 1 && selections[0] == 0
		if err := m.store.SetAttendance(p.GroupID, meeting.ID, author, going, now); err != nil {
			return err
		}
		m.cancelCall(meeting.ID)
		if going {
			go m.addAttendanceCalendar(m.groups.d.ctx, meeting.ID, p.GroupID, author, meeting.RSVPPollID)
		} else {
			go m.removeAttendanceCalendar(m.groups.d.ctx, meeting.ID, p.GroupID, author, meeting.RSVPPollID)
		}
		return nil
	}
	meeting, ok := m.store.FindPoll(p.GroupID, p.Channel, p.ID)
	if !ok {
		return nil
	}
	if len(selections) == 0 {
		return m.store.RemoveVote(p.GroupID, meeting.ID, author, now)
	}
	if len(selections) != 1 || selections[0] < 0 || selections[0] >= len(meeting.Slots) {
		return errors.New("invalid meetup vote")
	}
	return m.store.Vote(p.GroupID, meeting.ID, author, meeting.Slots[selections[0]].ID, now)
}

func (m *meetupManager) closePreviousPoll(ctx context.Context, msg group.Message, meeting meetup.Meeting) error {
	if m.groups == nil {
		return nil
	}
	for _, raw := range []string{meeting.PollID, meeting.RSVPPollID} {
		if raw == "" {
			continue
		}
		channel, pollID, ok := strings.Cut(raw, ":")
		if !ok || channel != msg.Channel {
			return errors.New("poll channel mismatch")
		}
		p, ok := m.groups.store.Get(pollID)
		if !ok {
			return errors.New("poll missing")
		}
		if p.Closed {
			continue
		}
		if _, err := m.groups.ClosePoll(ctx, msg, pollID); err != nil {
			return err
		}
	}
	return nil
}
func (m *meetupManager) acceptPollVote(p group.Poll, now time.Time) bool {
	meeting, ok := m.store.FindPoll(p.GroupID, p.Channel, p.ID)
	return !ok || (!meeting.Cancelled && !meeting.Closed && now.Before(meeting.Deadline))
}

func (m *meetupManager) lang(groupID, author string) string {
	if lang := m.a.userLang(groupID); lang != "" {
		return lang
	}
	return m.a.userLang(author)
}

func (m *meetupManager) recordPollName(p group.Poll, author, name string) {
	if name == "" {
		return
	}
	meeting, ok := m.store.FindPoll(p.GroupID, p.Channel, p.ID)
	if ok {
		_ = m.store.SetVoterName(p.GroupID, meeting.ID, author, name)
	}
}

type meetupCall struct{ cancel context.CancelFunc }

func (m *meetupManager) cancelCall(id string) {
	delete(m.bookingSelected, id)
	for batch, choice := range m.bookingChoices {
		if choice.meeting == id {
			delete(m.bookingChoices, batch)
		}
	}
	if call := m.calls[id]; call != nil {
		call.cancel()
	}
}
