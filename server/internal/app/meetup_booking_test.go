package app

import (
	"context"
	"errors"
	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/meetup"
)

func TestMeetupBookingRequiresOrganizerAndPending(t *testing.T) {
	a, d, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Meetup = true
	a.cfg.Location, _ = time.LoadLocation("Asia/Almaty")
	groups := newGroupManager(a, d)
	m := newMeetupManager(a, st, groups)
	a.meetup = m
	now := time.Now()
	slots := []meetup.Slot{{ID: "1", StartsAt: now.Add(72 * time.Hour)}, {ID: "2", StartsAt: now.Add(73 * time.Hour)}}
	meeting, err := st.Create(meetup.Input{GroupID: "tgg:1", Organizer: "tg:42", Activity: "футбол", District: "центр", Budget: 1000, Slots: slots}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Vote("tgg:1", meeting.ID, "tg:42", "1", now); err != nil {
		t.Fatal(err)
	}
	if _, err = st.Close("tgg:1", meeting.ID, meeting.Deadline); err != nil {
		t.Fatal(err)
	}
	venue := meetup.Venue{ID: "place", Name: "Арена", Phone: "+77001234567", Source: "2GIS"}
	if err = st.SetVenues("tgg:1", meeting.ID, "tg:42", []meetup.Venue{venue}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SelectVenue("tgg:1", meeting.ID, "tg:42", "place"); err != nil {
		t.Fatal(err)
	}
	if err = st.BindRSVPPoll("tgg:1", meeting.ID, "tg:42", "telegram", "rsvp"); err != nil {
		t.Fatal(err)
	}
	if err = st.SetAttendance("tgg:1", meeting.ID, "tg:42", true, now); err != nil {
		t.Fatal(err)
	}
	msg := group.Message{GroupID: "tgg:1", Author: group.Author{ID: "tg:43"}}
	if err = m.ProposeBooking(context.Background(), msg, meeting.ID, agent.MeetupBookingRequest{}); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatalf("wrong organizer: %v", err)
	}
	msg.Author.ID = "tg:42"
	if err = m.ProposeBooking(context.Background(), msg, meeting.ID, agent.MeetupBookingRequest{}); err != nil {
		t.Fatal(err)
	}
	act, err := a.actions.ResolveNumber("tg:42", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	pending, ok := a.pending.FindByBatch(act.BatchID)
	if !ok || pending.Kind != "meetup_booking" || pending.Decision != "" {
		t.Fatalf("pending=%+v", pending)
	}
	if got := a.resolveAction(context.Background(), act); got != "[internal note — booking details delivered; no booking or call has been made]" {
		t.Fatalf("result %s", got)
	}
	if got := a.resolveAction(context.Background(), act); got == "[internal note — booking details delivered; no booking or call has been made]" {
		t.Fatal("duplicate confirmation executed")
	}

	a.cfg.LiveCalls = true
	m.callCtx = context.Background()
	var check func() error
	var callCtx context.Context
	m.startCall = func(ctx context.Context, owner string, r livecalls.CallRequest, preflight func() error, done func()) (string, error) {
		callCtx, check = ctx, preflight
		if r.Booking.Kind != "field" || r.Booking.DurationMinutes != 90 || r.Booking.Name != "Алия" || r.BusinessPhone != venue.Phone {
			t.Fatalf("wrong call request: %+v", r)
		}
		return "started", nil
	}
	m.bookingChoices = map[string]meetupBookingChoice{"manual": {group: msg.GroupID, organizer: msg.Author.ID, meeting: meeting.ID, venue: venue.ID}}
	if result, handled := m.bookingChoiceAction(context.Background(), action.Action{BatchID: "manual", Owner: msg.GroupID, Group: msg.GroupID, Author: msg.Author.ID, Payload: "meetup_booking_choice:manual"}); !handled || result != "[internal note — confirmation shown to organizer; wait for explicit yes]" {
		t.Fatalf("manual choice: %s", result)
	}
	manualAct, err := a.actions.ResolveNumber("tg:42", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if result := a.resolveAction(context.Background(), manualAct); result != "[internal note — booking details delivered; no booking or call has been made]" {
		t.Fatalf("manual result: %s", result)
	}
	m.bookingChoices = map[string]meetupBookingChoice{"choice": {group: msg.GroupID, organizer: msg.Author.ID, meeting: meeting.ID, venue: venue.ID, input: agent.MeetupBookingRequest{Kind: "field", DurationMinutes: 90, Name: "Алия"}}}
	if result, handled := m.bookingChoiceAction(context.Background(), action.Action{BatchID: "choice", Owner: msg.GroupID, Group: msg.GroupID, Author: "tg:43", Payload: "meetup_booking_choice:call"}); !handled || result != "[meetup booking choice expired]" {
		t.Fatalf("other user: %s", result)
	}
	if result, handled := m.bookingChoiceAction(context.Background(), action.Action{BatchID: "choice", Owner: msg.GroupID, Group: msg.GroupID, Author: msg.Author.ID, Payload: "meetup_booking_choice:call"}); !handled || result != "[internal note — confirmation shown to organizer; wait for explicit yes]" {
		t.Fatalf("call choice: %s", result)
	}
	act, err = a.actions.ResolveNumber("tg:42", "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.resolveAction(context.Background(), act); got != "[internal note — wait for the progress message]" {
		t.Fatalf("live result: %s", got)
	}
	if check == nil || check() != nil {
		t.Fatal("valid snapshot rejected")
	}
	m.calendarMu.Lock()
	m.cancelCall(meeting.ID)
	m.calendarMu.Unlock()
	if callCtx.Err() == nil {
		t.Fatal("cancel did not stop call")
	}
	if err = st.SetAttendance("tgg:1", meeting.ID, "tg:42", false, now); err != nil {
		t.Fatal(err)
	}
	if check() == nil {
		t.Fatal("changed attendance accepted")
	}
}
