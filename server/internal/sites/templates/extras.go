package templates

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Calendar is a month grid with the event day marked — a fixture of almost every invitation.
type Calendar struct {
	Month    string // "Март 2026" / "Наурыз 2026"
	Weekdays []string
	Weeks    [][]CalDay
}

// CalDay is one cell; Day == 0 is an empty cell before the 1st or after the last day.
type CalDay struct {
	Day    int
	Marked bool
}

var (
	monthsRU = []string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}
	monthsKK = []string{"Қаңтар", "Ақпан", "Наурыз", "Сәуір", "Мамыр", "Маусым", "Шілде", "Тамыз", "Қыркүйек", "Қазан", "Қараша", "Желтоқсан"}
	wdaysRU  = []string{"Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"}
	wdaysKK  = []string{"Дс", "Сс", "Ср", "Бс", "Жм", "Сн", "Жс"}
)

func parseISO(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	return t, err == nil
}

func newCalendar(iso string, lang Lang) *Calendar {
	d, ok := parseISO(iso)
	if !ok {
		return nil
	}
	months, wd := monthsRU, wdaysRU
	if lang == LangKK {
		months, wd = monthsKK, wdaysKK
	}
	c := &Calendar{Month: months[d.Month()-1] + " " + d.Format("2006"), Weekdays: wd}
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	lead := (int(first.Weekday()) + 6) % 7 // Monday-first
	days := first.AddDate(0, 1, -1).Day()
	var week []CalDay
	for i := 0; i < lead; i++ {
		week = append(week, CalDay{})
	}
	for day := 1; day <= days; day++ {
		week = append(week, CalDay{Day: day, Marked: day == d.Day()})
		if len(week) == 7 {
			c.Weeks = append(c.Weeks, week)
			week = nil
		}
	}
	if len(week) > 0 {
		for len(week) < 7 {
			week = append(week, CalDay{})
		}
		c.Weeks = append(c.Weeks, week)
	}
	return c
}

// DateParts splits DateISO for designs that set the date as big numerals: 14 · 03 · 2026.
type DateParts struct{ Day, Month, Year string }

func dateParts(iso string) *DateParts {
	d, ok := parseISO(iso)
	if !ok {
		return nil
	}
	return &DateParts{Day: d.Format("02"), Month: d.Format("01"), Year: d.Format("2006")}
}

// countdownTarget is the event start in Asia/Almaty as RFC 3339, for the inline countdown script.
func countdownTarget(iso, clock string) string {
	d, ok := parseISO(iso)
	if !ok {
		return ""
	}
	h, m := 12, 0
	if t, err := time.Parse("15:04", strings.TrimSpace(clock)); err == nil {
		h, m = t.Hour(), t.Minute()
	}
	loc := time.FixedZone("ALMT", 5*3600)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc).Format(time.RFC3339)
}

// Names splits "Айгерим и Арман" / "Айгерим & Арман" into the two names for designs that stack
// them; a title that is not a couple stays whole in First.
type Names struct{ First, Second string }

var coupleSep = regexp.MustCompile(`\s+(?:и|&|және|мен|and|\+)\s+`)

// Longest is the rune length of the longer name; designs that set names huge size the type by it.
func (n Names) Longest() int {
	a, b := len([]rune(n.First)), len([]rune(n.Second))
	if b > a {
		a = b
	}
	if a < 4 {
		a = 4
	}
	return a
}

func splitNames(title string) Names {
	parts := coupleSep.Split(strings.TrimSpace(title), 2)
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return Names{First: parts[0], Second: parts[1]}
	}
	return Names{First: strings.TrimSpace(title)}
}

// monogram is "А&А" from the couple's initials (or one initial).
func monogram(title string) string {
	n := splitNames(title)
	a, b := initial(n.First), initial(n.Second)
	if b == "" {
		return a
	}
	return a + "&" + b
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// cleanColors keeps only #RRGGBB values (max 8), so they are safe in a style attribute.
func cleanColors(in []string) []string {
	var out []string
	for _, c := range in {
		c = strings.TrimSpace(c)
		if hexColor.MatchString(c) {
			out = append(out, c)
		}
		if len(out) == 8 {
			break
		}
	}
	return out
}

// programIcon picks a line icon for a program item by keywords (ru/kk), "" when nothing fits.
func programIcon(title string) string {
	t := strings.ToLower(title)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("торт"):
		return "cake"
	case has("церемон", "торжеств", "роспис", "регистрац", "неке", "бата", "никах", "некеқию"):
		return "rings"
	case has("сбор", "фуршет", "welcome", "жиналу", "аперитив", "встреча"):
		return "glasses"
	case has("ужин", "банкет", "кешкі ас", "дастархан", "застол"):
		return "dinner"
	case has("танц", "музык", "dj", "дискотек", "кеш би"):
		return "music"
	case has("фото", "фотосесс"):
		return "camera"
	case has("салют", "фейерверк", "финал", "заверш", "аяқта"):
		return "sparkle"
	}
	return "heart"
}

// firstUpper capitalises the first letter (Qwen sometimes writes «вечер»).
func firstUpper(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}
