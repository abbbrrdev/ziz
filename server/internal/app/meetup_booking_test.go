package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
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
	if err = m.ProposeBooking(context.Background(), msg, meeting.ID); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatalf("wrong organizer: %v", err)
	}
	msg.Author.ID = "tg:42"
	if err = m.ProposeBooking(context.Background(), msg, meeting.ID); err != nil {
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
}
