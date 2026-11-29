package businessmode

import "time"

func bookingTime(t time.Time, lang string) string {
	if lang == "ru" || lang == "" {
		return t.Format("02.01.2006 в 15:04")
	}
	return t.Format("02.01.2006 15:04")
}
