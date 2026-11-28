package meetup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func input(now time.Time) Input {
	return Input{GroupID: "tgg:1", Organizer: "tg:1", Activity: "футбол", District: "центр", Budget: 1000, Slots: []Slot{{"first", now.Add(48 * time.Hour)}, {"second", now.Add(50 * time.Hour)}}, Participants: []string{"tg:1", "tg:2", "tg:3"}}
}
func newStore(t *testing.T) *Store {
	t.Helper()
	s, e := Open(t.TempDir(), bytes.Repeat([]byte{3}, 32))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestVoteDeadlineAndOrganizer(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	m, e := s.Create(input(now), now)
	if e != nil {
		t.Fatal(e)
	}
	if !m.Deadline.Equal(now.Add(24 * time.Hour)) {
		t.Fatal(m.Deadline)
	}
	if e = s.BindPoll(m.GroupID, m.ID, m.Organizer, "telegram", "123"); e != nil {
		t.Fatal(e)
	}
	if _, ok := s.FindPoll(m.GroupID, "telegram", "123"); !ok {
		t.Fatal("poll not found")
	}
	for p, slot := range map[string]string{"tg:1": "first", "tg:2": "second", "tg:3": "second"} {
		if e = s.Vote(m.GroupID, m.ID, p, slot, now); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.Cancel(m.GroupID, m.ID, "tg:2"); !errors.Is(e, ErrOrganizer) {
		t.Fatal("non-organizer cancelled", e)
	}
	if _, e = s.Close(m.GroupID, m.ID, now); !errors.Is(e, ErrDeadline) {
		t.Fatal("closed early", e)
	}
	if e = s.Vote(m.GroupID, m.ID, "tg:4", "first", m.Deadline); !errors.Is(e, ErrClosed) {
		t.Fatal("vote at deadline", e)
	}
	result, e := s.Close(m.GroupID, m.ID, m.Deadline)
	if e != nil || result.Slot.ID != "second" || len(result.Going) != 2 {
		t.Fatalf("result=%+v err=%v", result, e)
	}
	if e = s.Reschedule(m.GroupID, m.ID, "tg:2", input(m.Deadline).Slots, m.Deadline); !errors.Is(e, ErrOrganizer) {
		t.Fatal("non-organizer moved", e)
	}
	if e = s.Reschedule(m.GroupID, m.ID, m.Organizer, input(m.Deadline).Slots, m.Deadline); e != nil {
		t.Fatal(e)
	}
	moved, _ := s.Get(m.GroupID, m.ID)
	if moved.Closed || len(moved.Votes) != 0 || moved.ChosenSlot != "" || moved.PollID != "" {
		t.Fatal("stale poll retained", moved)
	}
}
func TestReminderGroupCooldown(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, e := s.Create(input(now), now)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Vote(m.GroupID, m.ID, "tg:1", "first", now); e != nil {
		t.Fatal(e)
	}
	p, e := s.ClaimReminder(m.GroupID, m.ID, now)
	if e != nil || len(p) != 2 || p[0] != "tg:2" || p[1] != "tg:3" {
		t.Fatal(p, e)
	}
	if _, e = s.ClaimReminder(m.GroupID, m.ID, now.Add(time.Hour)); !errors.Is(e, ErrReminder) {
		t.Fatal("duplicate reminder", e)
	}
	other, e := s.Create(input(now), now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ClaimReminder(other.GroupID, other.ID, now.Add(5*time.Hour)); !errors.Is(e, ErrReminder) {
		t.Fatal("group cooldown", e)
	}
	if _, e = s.ClaimReminder(other.GroupID, other.ID, now.Add(6*time.Hour)); e != nil {
		t.Fatal(e)
	}
}
func TestEncryptedIsolationAndDeletion(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	s, e := Open(dir, key)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	m, e := s.Create(input(now), now)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "meetup.json"))
	if e != nil || bytes.Contains(raw, []byte("футбол")) || bytes.Contains(raw, []byte("tg:1")) {
		t.Fatal("not encrypted", e)
	}
	m.Slots[0].ID = "changed"
	m.Participants[0] = "changed"
	m.Votes["changed"] = "first"
	again, _ := s.Get("tgg:1", m.ID)
	if again.Slots[0].ID != "first" || again.Participants[0] != "tg:1" || len(again.Votes) != 0 {
		t.Fatal("shared memory", again)
	}
	if e = s.Vote("tgg:1", m.ID, "tg:2", "first", now); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DeleteOwner("tg:2"); e != nil {
		t.Fatal(e)
	}
	again, ok := s.Get("tgg:1", m.ID)
	if !ok || len(again.Votes) != 0 || len(again.Participants) != 2 {
		t.Fatal("participant deletion", again)
	}
	reloaded, e := Open(dir, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok = reloaded.Get("tgg:1", m.ID); !ok {
		t.Fatal("not persisted")
	}
	if _, e = reloaded.DeleteGroup("tgg:1"); e != nil {
		t.Fatal(e)
	}
	if _, ok = reloaded.Get("tgg:1", m.ID); ok {
		t.Fatal("not deleted")
	}
}
func TestPersistFailureRollsBack(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, e := s.Create(input(now), now)
	if e != nil {
		t.Fatal(e)
	}
	s.path = filepath.Join(t.TempDir(), "missing", "file")
	if e = s.Vote(m.GroupID, m.ID, "tg:1", "first", now); e == nil {
		t.Fatal("save unexpectedly worked")
	}
	got, _ := s.Get(m.GroupID, m.ID)
	if len(got.Votes) != 0 {
		t.Fatal("failed save changed in-memory state", got)
	}
}
func TestDeadlineShortNoticeAndTie(t *testing.T) {
	now := time.Now()
	in := input(now)
	in.Slots[0].StartsAt = now.Add(24 * time.Hour)
	if _, e := Deadline(now, in.Slots); !errors.Is(e, ErrDeadline) {
		t.Fatal("deadline not future", e)
	}
	m := Meeting{Input: input(now), Votes: map[string]string{"a": "first", "b": "second"}}
	if got := tally(m); got.Slot.ID != "first" {
		t.Fatal("tie must select first", got)
	}
}

func TestReminderWithoutRosterAllowsOneGenericReminder(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	in := input(now)
	in.Participants = nil
	m, err := s.Create(in, now)
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := s.ClaimReminder(m.GroupID, m.ID, now)
	if err != nil || len(recipients) != 0 {
		t.Fatalf("generic reminder: %v, %v", recipients, err)
	}
	if _, err = s.ClaimReminder(m.GroupID, m.ID, now.Add(time.Hour)); !errors.Is(err, ErrReminder) {
		t.Fatal("duplicate generic reminder", err)
	}
}
