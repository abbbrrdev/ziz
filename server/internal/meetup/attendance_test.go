package meetup

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func attendanceFixture(t *testing.T) (*Store, Meeting, time.Time) {
	t.Helper()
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
	if err = s.SetVenues(m.GroupID, m.ID, m.Organizer, []Venue{{ID: "place", Name: "Арена"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SelectVenue(m.GroupID, m.ID, m.Organizer, "place"); err != nil {
		t.Fatal(err)
	}
	return s, m, m.Deadline
}

func TestAttendanceBoundToOrganizerAndGroup(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, "other", "telegram", "id"); !errors.Is(err, ErrOrganizer) {
		t.Fatalf("wrong owner: %v", err)
	}
	if err := s.BindRSVPPoll("another", m.ID, m.Organizer, "telegram", "id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong group: %v", err)
	}
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "id"); err != nil {
		t.Fatal(err)
	}
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "second"); err == nil {
		t.Fatal("rebound poll")
	}
	if _, ok := s.FindRSVPPoll("another", "telegram", "id"); ok {
		t.Fatal("found foreign poll")
	}
	if _, ok := s.FindRSVPPoll(m.GroupID, "telegram", "id"); !ok {
		t.Fatal("poll missing")
	}
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err == nil {
		t.Fatal("calendar without RSVP")
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err == nil {
		t.Fatal("calendar after withdrawal")
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, m.Slots[0].StartsAt); !errors.Is(err, ErrClosed) {
		t.Fatalf("past event accepted: %v", err)
	}
}

func TestCalendarClaimAtomicAndPrivate(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "id"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now) == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("claims=%d", successes.Load())
	}
	snapshot, _ := s.Get(m.GroupID, m.ID)
	snapshot.Attendance["tg:2"] = false
	snapshot.CalendarAttempted["tg:2"] = false
	again, _ := s.Get(m.GroupID, m.ID)
	if !again.Attendance["tg:2"] || !again.CalendarAttempted["tg:2"] {
		t.Fatal("maps were not copied")
	}
	if _, err := s.DeleteOwner("tg:2"); err != nil {
		t.Fatal(err)
	}
	again, _ = s.Get(m.GroupID, m.ID)
	if _, ok := again.Attendance["tg:2"]; ok {
		t.Fatal("attendance survived data deletion")
	}
	if _, ok := again.CalendarAttempted["tg:2"]; ok {
		t.Fatal("calendar attempt survived data deletion")
	}
}

func TestCalendarClaimFailsClosedOnSaveError(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "id"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(t.TempDir(), "absent", "data")
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err == nil {
		t.Fatal("claim persisted despite error")
	}
	current, _ := s.Get(m.GroupID, m.ID)
	if current.CalendarAttempted["tg:2"] {
		t.Fatal("failed save changed state")
	}
}

func TestRescheduleInvalidatesAttendance(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "id"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:id", CalendarRecord{ID: "event", Source: "ziz"}); err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Hour)
	slots := []Slot{{ID: "a", StartsAt: later.Add(72 * time.Hour)}, {ID: "b", StartsAt: later.Add(73 * time.Hour)}}
	if err := s.Reschedule(m.GroupID, m.ID, m.Organizer, slots, later); err != nil {
		t.Fatal(err)
	}
	current, _ := s.Get(m.GroupID, m.ID)
	if current.RSVPPollID != "" || len(current.Attendance) != 0 || len(current.CalendarAttempted) != 0 || len(current.CalendarEvents) != 0 {
		t.Fatal("old consent retained")
	}
	if _, ok := s.FindRSVPPoll(m.GroupID, "telegram", "id"); ok {
		t.Fatal("old RSVP poll retained")
	}
}

func TestRecordCalendarRequiresCurrentConsentAndPoll(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "poll"); err != nil {
		t.Fatal(err)
	}
	record := CalendarRecord{ID: "event-secret", Source: "google"}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", record); err == nil {
		t.Fatal("record without consent")
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", record); err == nil {
		t.Fatal("record without claimed attempt")
	}
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:stale", record); err == nil {
		t.Fatal("stale poll accepted")
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", record); err == nil {
		t.Fatal("withdrawn consent accepted")
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar("another", m.ID, "tg:2", "telegram:poll", record); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong group: %v", err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", record); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", record); err == nil {
		t.Fatal("duplicate record accepted")
	}
	current, _ := s.Get(m.GroupID, m.ID)
	current.CalendarEvents["tg:2"] = CalendarRecord{ID: "changed"}
	current, _ = s.Get(m.GroupID, m.ID)
	if current.CalendarEvents["tg:2"] != record {
		t.Fatal("calendar records not copied")
	}
	if _, err := s.DeleteOwner("tg:2"); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(m.GroupID, m.ID)
	if len(current.CalendarEvents) != 0 {
		t.Fatal("record survived data deletion")
	}
}

func TestRecordCalendarRejectsCancelledOrFailedSave(t *testing.T) {
	for _, mode := range []string{"cancelled", "disk"} {
		t.Run(mode, func(t *testing.T) {
			s, m, now := attendanceFixture(t)
			if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "poll"); err != nil {
				t.Fatal(err)
			}
			if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
				t.Fatal(err)
			}
			if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err != nil {
				t.Fatal(err)
			}
			if mode == "cancelled" {
				if err := s.Cancel(m.GroupID, m.ID, m.Organizer); err != nil {
					t.Fatal(err)
				}
			} else {
				s.path = filepath.Join(t.TempDir(), "absent", "data")
			}
			if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", CalendarRecord{ID: "event", Source: "ziz"}); err == nil {
				t.Fatal("record unexpectedly succeeded")
			}
			current, _ := s.Get(m.GroupID, m.ID)
			if len(current.CalendarEvents) != 0 {
				t.Fatal("rejected record persisted")
			}
		})
	}
}

func TestRemoveCalendarKeepsAttemptAndChecksPoll(t *testing.T) {
	s, m, now := attendanceFixture(t)
	if err := s.BindRSVPPoll(m.GroupID, m.ID, m.Organizer, "telegram", "poll"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAttendance(m.GroupID, m.ID, "tg:2", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimCalendar(m.GroupID, m.ID, "tg:2", now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll", CalendarRecord{ID: "event", Source: "ziz"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveCalendar(m.GroupID, m.ID, "tg:2", "telegram:old"); err == nil {
		t.Fatal("old poll deleted record")
	}
	if err := s.Cancel(m.GroupID, m.ID, m.Organizer); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveCalendar(m.GroupID, m.ID, "tg:2", "telegram:poll"); err != nil {
		t.Fatal(err)
	}
	current, _ := s.Get(m.GroupID, m.ID)
	if len(current.CalendarEvents) != 0 || !current.CalendarAttempted["tg:2"] {
		t.Fatal("removal changed idempotency")
	}
}
