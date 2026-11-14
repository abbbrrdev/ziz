package helpers

import (
	"errors"
	"strings"
	"time"
)

const maxEntryLen = 400

// AddEntry appends one journal record (manual "сходил"/"пропустил", a text
// check-in, or the short note from a classified meal photo).
func (s *Store) AddEntry(owner, id, text string, done bool, at time.Time) (Entry, error) {
	text = compact(text, maxEntryLen)
	if text == "" {
		return Entry{}, errors.New("text is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(owner, id)
	if i < 0 {
		return Entry{}, errors.New("помощник не найден")
	}
	e := Entry{At: at, Text: text, Done: done}
	s.disk.Helpers[i].Entries = append(s.disk.Helpers[i].Entries, e)
	return e, s.saveLocked()
}

func compact(s string, limit int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

// Due returns every non-paused helper whose check-in time matches now's
// minute today, respecting Weekdays (empty means every day).
func (s *Store) Due(now time.Time) []Helper {
	s.mu.Lock()
	defer s.mu.Unlock()
	nowHM := now.Format("15:04")
	var out []Helper
	for _, h := range s.disk.Helpers {
		if h.Paused || !onSchedule(h, now) {
			continue
		}
		for _, t := range h.CheckinTimes {
			if t == nowHM {
				out = append(out, copyHelper(h))
				break
			}
		}
	}
	return out
}

func onSchedule(h Helper, now time.Time) bool {
	if len(h.Weekdays) == 0 {
		return true
	}
	today := int(now.Weekday())
	for _, d := range h.Weekdays {
		if d == today {
			return true
		}
	}
	return false
}

// Streak counts consecutive scheduled days, most recent first, that
// qualify: for Gym, a Done=true entry that day; for every other kind, any
// entry at all (there is no pass/fail for a meal note or a focus sprint).
// A scheduled day with no qualifying entry breaks the streak.
func Streak(h Helper, today time.Time) int {
	byDay := map[string]bool{}
	for _, e := range h.Entries {
		d := e.At.Format(time.DateOnly)
		if h.Kind != Gym || e.Done {
			byDay[d] = true
		}
	}
	streak := 0
	day := today
	for {
		if !onSchedule(h, day) {
			day = day.AddDate(0, 0, -1)
			continue
		}
		d := day.Format(time.DateOnly)
		if byDay[d] {
			streak++
			day = day.AddDate(0, 0, -1)
			continue
		}
		// Today not logged yet is not a break; any earlier scheduled day
		// without a Done=true entry stops the streak.
		if d == today.Format(time.DateOnly) {
			day = day.AddDate(0, 0, -1)
			continue
		}
		break
	}
	return streak
}

// AllowDailyMessage/MarkMessageSent enforce ZIZ_HELPERS_MAX_DAY — proactive
// check-ins per owner per local day, across all of their helpers combined.
func (s *Store) AllowDailyMessage(owner, today string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.DailyMsg == nil {
		return true
	}
	c, ok := s.disk.DailyMsg[owner]
	if !ok || c.Date != today {
		return true
	}
	return c.Count < limit
}

func (s *Store) MarkMessageSent(owner, today string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.DailyMsg == nil {
		s.disk.DailyMsg = map[string]dailyCount{}
	}
	c := s.disk.DailyMsg[owner]
	if c.Date != today {
		c = dailyCount{Date: today}
	}
	c.Count++
	s.disk.DailyMsg[owner] = c
	return s.saveLocked()
}
