package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/meetup"
)

func TestMeetupManagerPollVoteAndRights(t *testing.T) {
	groups, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(groups.a, st, groups)
	now := time.Now()
	budget := int64(1000)
	req := agent.MeetupCreateRequest{Activity: "игры", District: "центр", Budget: &budget, Slots: []string{now.Add(48 * time.Hour).Format(time.RFC3339), now.Add(50 * time.Hour).Format(time.RFC3339)}}
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}}
	result, err := m.Create(context.Background(), msg, req)
	if err != nil {
		t.Fatal(err)
	}
	meeting, ok := st.Get(msg.GroupID, result.ID)
	if !ok || meeting.PollID == "" {
		t.Fatal("poll not bound")
	}
	_, pollID, _ := strings.Cut(meeting.PollID, ":")
	poll, ok := groups.store.Get(pollID)
	if !ok {
		t.Fatal("group poll missing")
	}
	if err := m.recordPollVote(poll, "tg:2", []int{1}, now); err != nil {
		t.Fatal(err)
	}
	meeting, _ = st.Get(msg.GroupID, result.ID)
	if meeting.Votes["tg:2"] != "2" {
		t.Fatal("vote missing")
	}
	if err := m.recordPollVote(poll, "tg:2", nil, now); err != nil {
		t.Fatal(err)
	}
	meeting, _ = st.Get(msg.GroupID, result.ID)
	if len(meeting.Votes) != 0 {
		t.Fatal("vote not removed")
	}
}

func TestMeetupManagerAuthorization(t *testing.T) {
	groups, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(groups.a, st, groups)
	now := time.Now()
	budget := int64(0)
	req := agent.MeetupCreateRequest{Activity: "игры", District: "центр", Budget: &budget, Slots: []string{now.Add(48 * time.Hour).Format(time.RFC3339), now.Add(50 * time.Hour).Format(time.RFC3339)}}
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}}
	result, err := m.Create(context.Background(), msg, req)
	if err != nil {
		t.Fatal(err)
	}
	msg.Author.ID = "tg:2"
	if _, err = m.Cancel(context.Background(), msg, result.ID); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatal(err)
	}
	if _, err = m.Reschedule(context.Background(), msg, result.ID, req.Slots); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatal(err)
	}
	msg.Author.ID = "tg:1"
	if _, err = m.Cancel(context.Background(), msg, result.ID); err != nil {
		t.Fatal(err)
	}
	if err = m.ProposeBooking(context.Background(), msg, result.ID, agent.MeetupBookingRequest{}); err == nil {
		t.Fatal("booking unexpectedly available")
	}
}

func TestMeetupNativeVoteHookAndDeadline(t *testing.T) {
	groups, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	ch.caps.NativePolls = true
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(groups.a, st, groups)
	groups.a.meetup = m
	groups.a.cfg.Meetup = true
	now := time.Now()
	groups.a.clock = func() time.Time { return now }
	budget := int64(0)
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}}
	req := agent.MeetupCreateRequest{Activity: "футбол", District: "центр", Budget: &budget, Slots: []string{now.Add(72 * time.Hour).Format(time.RFC3339), now.Add(73 * time.Hour).Format(time.RFC3339)}}
	created, err := m.Create(context.Background(), msg, req)
	if err != nil {
		t.Fatal(err)
	}
	groups.NativeVoteWithName("telegram", "native", "tg:2", "Алия", []int{1})
	meeting, _ := st.Get(msg.GroupID, created.ID)
	if meeting.Votes["tg:2"] != "2" || meeting.VoterNames["tg:2"] != "Алия" {
		t.Fatalf("missing vote: %+v", meeting)
	}
	groups.NativeVoteWithName("telegram", "native", "tg:2", "Алия", nil)
	meeting, _ = st.Get(msg.GroupID, created.ID)
	if len(meeting.Votes) != 0 || len(meeting.VoterNames) != 0 {
		t.Fatal("withdrawal not recorded")
	}
	groups.a.clock = func() time.Time { return meeting.Deadline }
	groups.NativeVoteWithName("telegram", "native", "tg:3", "Тимур", []int{0})
	_, pollID, _ := strings.Cut(meeting.PollID, ":")
	poll, _ := groups.store.Get(pollID)
	if len(poll.Votes) != 0 {
		t.Fatal("late vote entered poll snapshot")
	}
}

func TestMeetupWhatsAppUsesNumberedTextEvenWhenNativePollsAvailable(t *testing.T) {
	groups, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	ch := &fakeGroupChannel{caps: group.Capabilities{NativePolls: true}}
	groups.AddChannel("whatsapp", ch)
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(groups.a, st, groups)
	groups.a.meetup = m
	groups.a.cfg.Meetup = true
	now := time.Now()
	budget := int64(500)
	msg := group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:1"}}
	req := agent.MeetupCreateRequest{Activity: "футбол", District: "центр", Budget: &budget, Slots: []string{now.Add(72 * time.Hour).Format(time.RFC3339), now.Add(73 * time.Hour).Format(time.RFC3339)}}
	created, err := m.Create(context.Background(), msg, req)
	if err != nil {
		t.Fatal(err)
	}
	meeting, _ := st.Get(msg.GroupID, created.ID)
	_, pollID, _ := strings.Cut(meeting.PollID, ":")
	poll, _ := groups.store.Get(pollID)
	if poll.NativeID != "" {
		t.Fatal("must use numbered text in WhatsApp")
	}
	replies, _ := ch.snapshot()
	if len(replies) == 0 || !strings.Contains(replies[0], "1)") {
		t.Fatalf("missing numbered poll: %v", replies)
	}
	groups.Incoming(group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:2", Name: "Алия"}, Text: "2"})
	meeting, _ = st.Get(msg.GroupID, created.ID)
	if meeting.Votes["wa:2"] != "2" {
		t.Fatal("numbered vote was not recorded")
	}
}
