package group

import (
	"testing"
	"time"
)

func TestScheduledReminderLimitAndDisable(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	c, err := s.CreateCollection("tgg:1", "tg:1", "tg:1", "", "подарок", 5000, nil, true, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SetCollectionMembers(c.GroupID, c.ID, c.CreatorID, []Author{{ID: "tg:1", Name: "Ра"}, {ID: "tg:2", Name: "Ben"}, {ID: "tg:3", Name: "Ann"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.MarkCollection(c.GroupID, c.ID, Author{ID: "tg:3", Name: "Ann"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		_, users, err := s.ReserveScheduledReminder(c.GroupID, c.ID, now.Add(time.Duration(i)*24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if i < 3 && (len(users) != 1 || users[0].ID != "tg:2") {
			t.Fatalf("day %d: %+v", i, users)
		}
		if i == 3 && len(users) != 0 {
			t.Fatalf("fourth: %+v", users)
		}
		if i == 0 {
			_, again, err := s.ReserveScheduledReminder(c.GroupID, c.ID, now.Add(time.Hour))
			if err != nil || len(again) != 0 {
				t.Fatal("same day", again, err)
			}
		}
	}
	c2, err := s.CreateCollection("tgg:2", "tg:1", "tg:1", "", "торт", 5000, nil, true, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SetCollectionMembers(c2.GroupID, c2.ID, c2.CreatorID, []Author{{ID: "tg:2", Name: "Ben"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DisableCollectionReminders(c2.GroupID, "tg:2"); err == nil {
		t.Fatal("non creator disabled")
	}
	if ok, err := s.DisableCollectionReminders(c2.GroupID, "tg:1"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	_, users, err := s.ReserveScheduledReminder(c2.GroupID, c2.ID, now)
	if err != nil || len(users) != 0 {
		t.Fatal(users, err)
	}
}
