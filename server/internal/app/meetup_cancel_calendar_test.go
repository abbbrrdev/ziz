package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/store"
)

func TestMeetupOrganizerCancelRemovesRSVPCalendar(t *testing.T) {
	ctx := context.Background()
	groups, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	a := groups.a
	a.cfg.Meetup = true
	var err error
	a.calendar, err = calendar.NewService(t.TempDir(), testKey, a.cfg.Location, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(a, st, groups)
	a.meetup = m
	now := time.Now()
	budget := int64(0)
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}}
	request := agent.MeetupCreateRequest{Activity: "футбол", District: "центр", Budget: &budget, Slots: []string{now.Add(72 * time.Hour).Format(time.RFC3339), now.Add(73 * time.Hour).Format(time.RFC3339)}}
	created, err := m.Create(ctx, msg, request)
	if err != nil {
		t.Fatal(err)
	}
	meeting, _ := st.Get(msg.GroupID, created.ID)
	if err = st.Vote(msg.GroupID, meeting.ID, "tg:2", "1", now); err != nil {
		t.Fatal(err)
	}
	if _, err = st.Close(msg.GroupID, meeting.ID, meeting.Deadline); err != nil {
		t.Fatal(err)
	}
	if err = st.SetVenues(msg.GroupID, meeting.ID, msg.Author.ID, []meetup.Venue{{ID: "v", Name: "Поле", Address: "Центр"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SelectVenue(msg.GroupID, meeting.ID, msg.Author.ID, "v"); err != nil {
		t.Fatal(err)
	}
	if err = m.startAttendancePoll(ctx, msg.GroupID, meeting.ID, msg.Author.ID); err != nil {
		t.Fatal(err)
	}
	meeting, _ = st.Get(msg.GroupID, meeting.ID)
	_, pollID, _ := strings.Cut(meeting.RSVPPollID, ":")
	poll, ok := groups.store.Get(pollID)
	if !ok {
		t.Fatal("attendance poll missing")
	}
	if err = a.store.AppendHistory("tg:2", store.Turn{Role: "user", Text: "привет", At: now}); err != nil {
		t.Fatal(err)
	}
	if err = m.recordPollVote(poll, "tg:2", []int{0}, now); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		meeting, _ = st.Get(msg.GroupID, meeting.ID)
		if _, ok := meeting.CalendarEvents["tg:2"]; ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := meeting.CalendarEvents["tg:2"]; !ok {
		t.Fatal("RSVP calendar event was not recorded")
	}
	provider, _ := a.calendar.Provider("tg:2")
	check := func(want int) {
		t.Helper()
		events, e := provider.List(ctx, now, now.Add(96*time.Hour))
		if e != nil || len(events) != want {
			t.Fatalf("calendar events=%v, err=%v, want=%d", events, e, want)
		}
	}
	check(1)
	other := msg
	other.Author.ID = "tg:3"
	if _, err = m.Cancel(ctx, other, meeting.ID); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatalf("non-organizer cancellation: %v", err)
	}
	check(1)
	if _, err = m.Cancel(ctx, msg, meeting.ID); err != nil {
		t.Fatal(err)
	}
	check(0)
	cancelled, _ := st.Get(msg.GroupID, meeting.ID)
	if !cancelled.Cancelled || len(cancelled.CalendarEvents) != 0 {
		t.Fatalf("state: %+v", cancelled)
	}
}
