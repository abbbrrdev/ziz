package elder

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Quiet hours: Ziz never places an outbound call to someone in elder mode
// in this window, regardless of what a reminder's schedule says — see
// InQuietHours, Due.
const (
	quietHourStart = 22 // 22:00
	quietHourEnd   = 8  // 08:00
)

// maxConsecutiveMisses auto-pauses a reminder after this many ring-with-no-
// answer days in a row (Store.MissedCall) — see Reminder.Paused.
const maxConsecutiveMisses = 3

// InQuietHours reports whether "HH:MM" falls inside Ziz's fixed quiet hours
// for elder mode (22:00–08:00) — it never places an outbound call to an
// elder in this window, and AddReminder refuses to schedule one then.
func InQuietHours(hhmm string) bool {
	t, err := time.Parse("15:04", strings.TrimSpace(hhmm))
	if err != nil {
		return false
	}
	return quietHour(t.Hour())
}

func quietHour(h int) bool { return h >= quietHourStart || h < quietHourEnd }

// AddReminder appends one scheduled call (e.g. «вечерние таблетки» at
// "20:00") to the elder's schedule. Rejects a time inside quiet hours.
func (s *Store) AddReminder(phone, at, text string) (Reminder, error) {
	phone = normalizePhone(phone)
	at = strings.TrimSpace(at)
	text = strings.TrimSpace(text)
	if _, err := time.Parse("15:04", at); err != nil {
		return Reminder{}, errors.New("время должно быть в формате HH:MM")
	}
	if InQuietHours(at) {
		return Reminder{}, fmt.Errorf("%s — тихие часы (%02d:00–%02d:00), Ziz не звонит в это время; выбери другое", at, quietHourStart, quietHourEnd)
	}
	if text == "" {
		return Reminder{}, errors.New("text is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return Reminder{}, errors.New("elder not found")
	}
	r := Reminder{ID: fmt.Sprintf("r%d", len(s.disk.Elders[i].Schedule)+1), Time: at, Text: text}
	s.disk.Elders[i].Schedule = append(s.disk.Elders[i].Schedule, r)
	return r, s.saveLocked()
}

// RemoveReminder drops one scheduled call by id.
func (s *Store) RemoveReminder(phone, id string) error {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return errors.New("elder not found")
	}
	before := len(s.disk.Elders[i].Schedule)
	sched := s.disk.Elders[i].Schedule[:0]
	for _, r := range s.disk.Elders[i].Schedule {
		if r.ID != id {
			sched = append(sched, r)
		}
	}
	if len(sched) == before {
		return errors.New("reminder not found")
	}
	s.disk.Elders[i].Schedule = sched
	return s.saveLocked()
}

// ResumeReminder lifts the automatic pause (maxConsecutiveMisses) and resets
// the miss streak. Intended to run only after the elder herself has
// confirmed on a call that she's fine — see docs/architecture/elder.md.
func (s *Store) ResumeReminder(phone, id string) error {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return errors.New("elder not found")
	}
	r := &s.disk.Elders[i]
	found := false
	for idx := range r.Schedule {
		if r.Schedule[idx].ID == id {
			r.Schedule[idx].Paused = false
			found = true
		}
	}
	if !found {
		return errors.New("reminder not found")
	}
	if r.Missed != nil {
		r.Missed[id] = 0
	}
	return s.saveLocked()
}

// SetNotes replaces the free-form notes a helper keeps about the elder
// (medication names, doctor, anything Ziz should know when answering her).
func (s *Store) SetNotes(phone, notes string) error {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return errors.New("elder not found")
	}
	s.disk.Elders[i].Notes = strings.TrimSpace(notes)
	return s.saveLocked()
}

// DueReminder is one scheduled call that should be placed right now.
type DueReminder struct {
	Elder    Elder
	Reminder Reminder
}

// Due returns every scheduled, non-paused reminder whose HH:MM matches
// now's minute and that has not already been handled (called or marked
// missed) today — nothing is ever due without AreaHelp consent, or during
// quiet hours, no matter what a reminder's own time says.
func (s *Store) Due(now time.Time) []DueReminder {
	s.mu.Lock()
	defer s.mu.Unlock()
	if quietHour(now.Hour()) {
		return nil
	}
	today := now.Format(time.DateOnly)
	nowHM := now.Format("15:04")
	var out []DueReminder
	for _, r := range s.disk.Elders {
		if !r.ConsentHelp {
			continue
		}
		for _, rem := range r.Schedule {
			if rem.Paused || rem.Time != nowHM {
				continue
			}
			if r.LastSent[rem.ID] == today {
				continue
			}
			out = append(out, DueReminder{Elder: copyElder(r.Elder), Reminder: rem})
		}
	}
	return out
}

// MarkReminderCalled records a reminder call that was answered: idempotent
// for today and resets the missed-call streak.
func (s *Store) MarkReminderCalled(phone, reminderID string, today time.Time) error {
	return s.markReminder(phone, reminderID, today, true)
}

// MissedCall records a reminder call that rang without an answer and
// returns the new consecutive-miss count (used to escalate to helpers after
// two misses in a row) and whether this call just auto-paused the reminder
// (maxConsecutiveMisses) — see docs/tasks/19-elder-mode.md.
func (s *Store) MissedCall(phone, reminderID string, today time.Time) (count int, pausedNow bool, err error) {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return 0, false, errors.New("elder not found")
	}
	r := &s.disk.Elders[i]
	if r.Missed == nil {
		r.Missed = map[string]int{}
	}
	r.Missed[reminderID]++
	count = r.Missed[reminderID]
	if r.LastSent == nil {
		r.LastSent = map[string]string{}
	}
	r.LastSent[reminderID] = today.Format(time.DateOnly)
	if count >= maxConsecutiveMisses {
		for idx := range r.Schedule {
			if r.Schedule[idx].ID == reminderID && !r.Schedule[idx].Paused {
				r.Schedule[idx].Paused = true
				pausedNow = true
			}
		}
	}
	return count, pausedNow, s.saveLocked()
}

func (s *Store) markReminder(phone, reminderID string, today time.Time, answered bool) error {
	phone = normalizePhone(phone)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(phone)
	if i < 0 {
		return errors.New("elder not found")
	}
	r := &s.disk.Elders[i]
	if r.LastSent == nil {
		r.LastSent = map[string]string{}
	}
	r.LastSent[reminderID] = today.Format(time.DateOnly)
	if answered {
		if r.Missed == nil {
			r.Missed = map[string]int{}
		}
		r.Missed[reminderID] = 0
	}
	return s.saveLocked()
}

// ReminderStatus is one scheduled reminder as it stood at the end of a day.
type ReminderStatus struct {
	Reminder Reminder
	Missed   int // 0 means the last attempt today was answered
}

// DailySummary is one elder's reminder activity for a day, for the once-a-day
// digest to her helpers.
type DailySummary struct {
	Elder     Elder
	Reminders []ReminderStatus
}

// DailySummaries returns one entry per elder with AreaDigest consent who had
// at least one scheduled reminder handled today.
func (s *Store) DailySummaries(now time.Time) []DailySummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	today := now.Format(time.DateOnly)
	var out []DailySummary
	for _, r := range s.disk.Elders {
		if !r.ConsentDigest {
			continue
		}
		var statuses []ReminderStatus
		for _, rem := range r.Schedule {
			if r.LastSent[rem.ID] != today {
				continue
			}
			statuses = append(statuses, ReminderStatus{Reminder: rem, Missed: r.Missed[rem.ID]})
		}
		if len(statuses) > 0 {
			out = append(out, DailySummary{Elder: copyElder(r.Elder), Reminders: statuses})
		}
	}
	return out
}
