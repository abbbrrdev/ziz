package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
)

type reminderTestChannel struct {
	*fakeGroupChannel
	mentions [][]group.Author
}

func (c *reminderTestChannel) MentionMembers(_ context.Context, _ group.Message, _ string, users []group.Author) error {
	c.mentions = append(c.mentions, append([]group.Author(nil), users...))
	return nil
}
func TestCollectionReminderSchedule(t *testing.T) {
	m, base, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	ch := &reminderTestChannel{fakeGroupChannel: base}
	m.AddChannel("telegram", ch)
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 19, 0, 0, 0, loc)
	c, err := m.store.CreateCollection("tgg:1", "tg:1", "tg:1", "", "торт", 5000, nil, true, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.store.SetCollectionMembers(c.GroupID, c.ID, c.CreatorID, []group.Author{{ID: "tg:1", Name: "A"}, {ID: "tg:2", Name: "B"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	m.sendDueCollectionReminders(context.Background(), now.Add(-time.Minute))
	if len(ch.mentions) != 0 {
		t.Fatal("sent before 19:00")
	}
	for day := 0; day < 4; day++ {
		m.sendDueCollectionReminders(context.Background(), now.Add(time.Duration(day)*24*time.Hour))
		m.sendDueCollectionReminders(context.Background(), now.Add(time.Duration(day)*24*time.Hour))
	}
	if len(ch.mentions) != 3 || len(ch.mentions[0]) != 1 || ch.mentions[0][0].ID != "tg:2" {
		t.Fatalf("mentions: %+v", ch.mentions)
	}
}
