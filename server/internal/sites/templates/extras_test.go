package templates

import "testing"

func TestCalendarMarchMondayFirst(t *testing.T) {
	c := newCalendar("2026-03-14", LangRU)
	if c == nil || c.Month != "Март 2026" {
		t.Fatalf("bad calendar: %+v", c)
	}
	// 1 March 2026 is a Sunday: six empty cells, then the 1st.
	if c.Weeks[0][5].Day != 0 || c.Weeks[0][6].Day != 1 {
		t.Fatalf("first week wrong: %+v", c.Weeks[0])
	}
	marked := 0
	for _, w := range c.Weeks {
		if len(w) != 7 {
			t.Fatalf("week of %d days", len(w))
		}
		for _, d := range w {
			if d.Marked {
				marked++
				if d.Day != 14 {
					t.Fatalf("marked %d", d.Day)
				}
			}
		}
	}
	if marked != 1 {
		t.Fatalf("marked %d days", marked)
	}
	if k := newCalendar("2026-03-14", LangKK); k.Month != "Наурыз 2026" {
		t.Fatalf("kk month %q", k.Month)
	}
	if newCalendar("14 марта", LangRU) != nil {
		t.Fatal("non-ISO date must give no calendar")
	}
}

func TestSplitNamesAndMonogram(t *testing.T) {
	cases := map[string]Names{
		"Айгерим и Арман":    {"Айгерим", "Арман"},
		"Айгерим & Арман":    {"Айгерим", "Арман"},
		"Аружан мен Дәулет":  {"Аружан", "Дәулет"},
		"Аружан және Дәулет": {"Аружан", "Дәулет"},
		"Свадьба Ильи":       {"Свадьба Ильи", ""},
		"Ирина Иванова":      {"Ирина Иванова", ""},
	}
	for in, want := range cases {
		if got := splitNames(in); got != want {
			t.Errorf("%q: %+v", in, got)
		}
	}
	if m := monogram("Әсем и Ұлан"); m != "Ә&Ұ" {
		t.Errorf("monogram %q", m)
	}
}

func TestCleanColorsAndCountdown(t *testing.T) {
	got := cleanColors([]string{" #aabbcc", "red", "#123", "#000000;x", "#FFFFFF"})
	if len(got) != 2 || got[0] != "#aabbcc" || got[1] != "#FFFFFF" {
		t.Fatalf("cleanColors %v", got)
	}
	if ct := countdownTarget("2026-03-14", "17:30"); ct != "2026-03-14T17:30:00+05:00" {
		t.Fatalf("countdown %q", ct)
	}
	if countdownTarget("", "") != "" {
		t.Fatal("empty date must give no countdown")
	}
	if programIcon("Торжественная церемония") != "rings" || programIcon("Что-то") != "heart" {
		t.Fatal("programIcon")
	}
}
