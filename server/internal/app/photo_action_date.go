package app

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var errPhotoDateTimeMissing = errors.New("photo event time is missing")
var photoClock = regexp.MustCompile(`(?:^|\s)(?:в\s+)?(\d{1,2})(?::(\d{2}))?\s*(вечера|утра|дня|ночи)?\s*$`)
var photoNumericDate = regexp.MustCompile(`^(\d{1,2})[./](\d{1,2})(?:[./](\d{4}))?$`)
var photoWordsDate = regexp.MustCompile(`^(\d{1,2})\s+(января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря)(?:\s+(\d{4}))?$`)

var photoMonths = map[string]time.Month{"января": time.January, "февраля": time.February, "марта": time.March, "апреля": time.April, "мая": time.May, "июня": time.June, "июля": time.July, "августа": time.August, "сентября": time.September, "октября": time.October, "ноября": time.November, "декабря": time.December}
var photoWeekdays = map[string]time.Weekday{"понедельник": time.Monday, "вторник": time.Tuesday, "среду": time.Wednesday, "четверг": time.Thursday, "пятницу": time.Friday, "субботу": time.Saturday, "воскресенье": time.Sunday}

// parsePhotoClarification resolves only a date-bearing message. If the answer
// omits its time, reuse a clearly extracted clock from the photo, never invent it.
func parsePhotoClarification(raw, originalStartsAt string, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil || now.IsZero() {
		return time.Time{}, errors.New("photo date timezone unavailable")
	}
	now = now.In(loc)
	s := strings.ToLower(strings.TrimSpace(raw))
	if t, e := time.ParseInLocation("2006-01-02 15:04", s, loc); e == nil {
		if t.After(now) {
			return t, nil
		}
		return time.Time{}, errors.New("photo date is not future")
	}
	// A clock must include ':' or a day-period marker; bare numbers are dates,
	// not enough evidence to infer an hour.
	hour, minute, hasTime := 0, 0, false
	if match := photoClock.FindStringSubmatchIndex(s); match != nil {
		h := s[match[2]:match[3]]
		minuteText, period := "", ""
		if match[4] >= 0 {
			minuteText = s[match[4]:match[5]]
		}
		if match[6] >= 0 {
			period = s[match[6]:match[7]]
		}
		if minuteText != "" || period != "" {
			hour, _ = strconv.Atoi(h)
			if minuteText != "" {
				minute, _ = strconv.Atoi(minuteText)
			}
			if period != "" {
				if hour < 1 || hour > 12 {
					return time.Time{}, errors.New("invalid photo hour")
				}
				if (period == "вечера" || period == "дня") && hour < 12 {
					hour += 12
				}
				if (period == "утра" || period == "ночи") && hour == 12 {
					hour = 0
				}
			}
			if hour > 23 || minute > 59 {
				return time.Time{}, errors.New("invalid photo clock")
			}
			s = strings.TrimSpace(s[:match[0]])
			hasTime = true
		}
	}
	year, month, day, explicitYear := now.Year(), time.Month(0), 0, false
	switch s {
	case "сегодня":
		month, day = now.Month(), now.Day()
	case "завтра":
		d := now.AddDate(0, 0, 1)
		year, month, day = d.Date()
	default:
		weekdayText := strings.TrimPrefix(s, "в эту ")
		if weekdayText == s {
			weekdayText = strings.TrimPrefix(s, "в этот ")
		}
		if weekdayText != s {
			if weekday, ok := photoWeekdays[weekdayText]; ok {
				delta := (int(weekday) - int(now.Weekday()) + 7) % 7
				d := now.AddDate(0, 0, delta)
				year, month, day = d.Date()
			}
		}
		if month == 0 {
			if m := photoNumericDate.FindStringSubmatch(s); m != nil {
				day, _ = strconv.Atoi(m[1])
				n, _ := strconv.Atoi(m[2])
				month = time.Month(n)
				if m[3] != "" {
					year, _ = strconv.Atoi(m[3])
					explicitYear = true
				}
			} else if m := photoWordsDate.FindStringSubmatch(s); m != nil {
				day, _ = strconv.Atoi(m[1])
				month = photoMonths[m[2]]
				if m[3] != "" {
					year, _ = strconv.Atoi(m[3])
					explicitYear = true
				}
			} else {
				return time.Time{}, errors.New("photo date not recognized")
			}
		}
	}
	if !hasTime {
		if h, m, ok := photoOriginalClock(originalStartsAt); ok {
			hour, minute, hasTime = h, m, true
		}
	}
	if !hasTime {
		return time.Time{}, errPhotoDateTimeMissing
	}
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, errors.New("invalid photo date")
	}
	t := time.Date(year, month, day, hour, minute, 0, 0, loc)
	valid := t.Year() == year && t.Month() == month && t.Day() == day
	absolute := photoNumericDate.MatchString(s) || photoWordsDate.MatchString(s)
	if absolute && !explicitYear && (!valid || !t.After(now)) {
		// Feb 29 may require several years; reject normalized invalid dates.
		for y := year + 1; y <= year+8; y++ {
			candidate := time.Date(y, month, day, hour, minute, 0, 0, loc)
			if candidate.Month() == month && candidate.Day() == day && candidate.After(now) {
				t, valid = candidate, true
				break
			}
		}
	}
	if !valid || !t.After(now) {
		return time.Time{}, errors.New("photo date is invalid or not future")
	}
	return t, nil
}

func photoOriginalClock(raw string) (int, int, bool) {
	s := strings.TrimSpace(raw)
	if i := strings.LastIndexByte(s, ' '); i >= 0 {
		s = s[i+1:]
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}
