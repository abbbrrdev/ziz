package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/meetup"
)

func TestMeetupTickReminderAndClose(t *testing.T) {
	groups, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	groups.a.cfg.Meetup = true
	m := newMeetupManager(groups.a, st, groups)
	now := time.Now()
	budget := int64(0)
	msg := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1"}}
	req := agent.MeetupCreateRequest{Activity: "игры", District: "центр", Budget: &budget, Slots: []string{now.Add(48 * time.Hour).Format(time.RFC3339), now.Add(50 * time.Hour).Format(time.RFC3339)}}
	result, err := m.Create(context.Background(), msg, req)
	if err != nil {
		t.Fatal(err)
	}
	meeting, _ := st.Get(msg.GroupID, result.ID)
	before, _ := ch.snapshot()
	m.tick(context.Background(), meeting.CreatedAt.Add(13*time.Hour))
	m.tick(context.Background(), meeting.CreatedAt.Add(14*time.Hour))
	after, _ := ch.snapshot()
	if len(after) != len(before)+1 {
		t.Fatalf("reminder count: %d", len(after)-len(before))
	}
	m.tick(context.Background(), meeting.Deadline)
	m.tick(context.Background(), meeting.Deadline.Add(time.Minute))
	after, _ = ch.snapshot()
	if len(after) != len(before)+2 {
		t.Fatalf("result count: %d", len(after)-len(before))
	}
	meeting, _ = st.Get(msg.GroupID, result.ID)
	if !meeting.Closed {
		t.Fatal("not closed")
	}
}
