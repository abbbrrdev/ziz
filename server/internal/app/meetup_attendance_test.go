package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/store"
)

func TestMeetupAttendanceCreatesAndWithdrawsCalendarOnlyForPrivateChat(t *testing.T) {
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
	created, err := m.Create(context.Background(), msg, request)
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
	venue := meetup.Venue{ID: "v", Name: "Поле", Address: "Центр"}
	if err = st.SetVenues(msg.GroupID, meeting.ID, msg.Author.ID, []meetup.Venue{venue}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SelectVenue(msg.GroupID, meeting.ID, msg.Author.ID, "v"); err != nil {
		t.Fatal(err)
	}
	if err = m.startAttendancePoll(context.Background(), msg.GroupID, meeting.ID, msg.Author.ID); err != nil {
		t.Fatal(err)
	}
	meeting, _ = st.Get(msg.GroupID, meeting.ID)
	_, pollID, _ := strings.Cut(meeting.RSVPPollID, ":")
	poll, ok := groups.store.Get(pollID)
	if !ok {
		t.Fatal("no RSVP poll")
	}
	if err = a.store.AppendHistory("tg:2", store.Turn{Role: "user", Text: "привет", At: now}); err != nil {
		t.Fatal(err)
	}
	if err = m.recordPollVote(poll, "tg:2", []int{0}, now); err != nil {
		t.Fatal(err)
	}
	if err = m.recordPollVote(poll, "tg:3", []int{0}, now); err != nil {
		t.Fatal(err)
	}
	provider, _ := a.calendar.Provider("tg:2")
	wait := func(want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			events, e := provider.List(context.Background(), now, now.Add(96*time.Hour))
			if e == nil && len(events) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("calendar did not reach %d entries", want)
	}
	wait(1)
	unknown, _ := a.calendar.Provider("tg:3")
	events, err := unknown.List(context.Background(), now, now.Add(96*time.Hour))
	if err != nil || len(events) != 0 {
		t.Fatalf("calendar without private chat: %v %v", events, err)
	}
	if err = m.recordPollVote(poll, "tg:2", []int{1}, now); err != nil {
		t.Fatal(err)
	}
	wait(0)
}
