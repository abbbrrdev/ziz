package meetup

import (
	"testing"
	"time"
)

func TestEventRemindersClaimOnceAndSkipPast(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, err := s.Create(input(now), now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Vote(m.GroupID, m.ID, "tg:2", "first", now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Close(m.GroupID, m.ID, m.Deadline); err != nil {
		t.Fatal(err)
	}
	if err = s.SetVenues(m.GroupID, m.ID, m.Organizer, []Venue{{ID: "v", Name: "Арена"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SelectVenue(m.GroupID, m.ID, m.Organizer, "v"); err != nil {
		t.Fatal(err)
	}
	start := m.Slots[0].StartsAt
	for _, tt := range []struct {
		at   time.Time
		want int
	}{{start.Add(-3 * time.Hour), 180}, {start.Add(-2 * time.Hour), 0}, {start.Add(-30 * time.Minute), 30}, {start.Add(-time.Minute), 0}, {start, 0}} {
		got, err := s.ClaimEventReminder(m.GroupID, m.ID, tt.at)
		if tt.want == 0 {
			if err == nil {
				t.Fatalf("unexpected reminder at %v", tt.at)
			}
		} else if err != nil || got != tt.want {
			t.Fatalf("got=%d err=%v want=%d", got, err, tt.want)
		}
	}
}
