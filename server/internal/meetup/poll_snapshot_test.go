package meetup

import (
	"errors"
	"testing"
	"time"
)

func TestCloseUsesPollSnapshotAndRejectsStalePoll(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, err := s.Create(input(now), now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BindPoll(m.GroupID, m.ID, m.Organizer, "telegram", "old"); err != nil {
		t.Fatal(err)
	}
	if err = s.Reschedule(m.GroupID, m.ID, m.Organizer, []Slot{{"new1", now.Add(72 * time.Hour)}, {"new2", now.Add(73 * time.Hour)}}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = s.BindPoll(m.GroupID, m.ID, m.Organizer, "telegram", "new"); err != nil {
		t.Fatal(err)
	}
	later := now.Add(25 * time.Hour)
	if _, err = s.CloseWithPollSnapshot(m.GroupID, m.ID, "telegram:old", nil, later); !errors.Is(err, ErrClosed) {
		t.Fatalf("stale poll closed new vote: %v", err)
	}
	result, err := s.CloseWithPollSnapshot(m.GroupID, m.ID, "telegram:new", map[string][]int{"tg:9": {1}}, later)
	if err != nil || result.Slot.ID != "new2" || len(result.Going) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
