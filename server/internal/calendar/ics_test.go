package calendar

import (
	"strings"
	"testing"
	"time"
)

func TestBuildICSGolden(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, loc)
	events := []Event{
		{ID: "e1", Title: "Ужин с Даной", Location: "Хинкальная, Кунаева 10", Start: start, End: start.Add(2 * time.Hour),
			Notes: "Стол на 4; принёс подтверждение, запятая, в тексте"},
	}

	want := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//Ziz//Calendar//RU",
		"CALSCALE:GREGORIAN",
		"METHOD:PUBLISH",
		"X-WR-CALNAME:Ziz",
		"X-WR-TIMEZONE:Asia/Almaty",
		"BEGIN:VTIMEZONE",
		"TZID:Asia/Almaty",
		"BEGIN:STANDARD",
		"DTSTART:19700101T000000",
		"TZOFFSETFROM:+0500",
		"TZOFFSETTO:+0500",
		"TZNAME:+05",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:e1@ziz",
		"DTSTAMP:20261109T120000Z",
		"DTSTART;TZID=Asia/Almaty:20261113T190000",
		"DTEND;TZID=Asia/Almaty:20261113T210000",
		"SUMMARY:Ужин с Даной",
		`LOCATION:Хинкальная\, Кунаева 10`,
		"DESCRIPTION:Стол на 4\\; принёс подтверждение\\, з", // folded at 75 octets
		" апятая\\, в тексте",
		"BEGIN:VALARM",
		"ACTION:DISPLAY",
		"DESCRIPTION:Пора выезжать — Ужин с Даной\\, Хинк", // folded at 75 octets
		" альная\\, Кунаева 10",
		"TRIGGER:-PT30M",
		"END:VALARM",
		"END:VEVENT",
		"END:VCALENDAR",
		"",
	}, "\r\n")

	got := BuildICS("Ziz", events, loc, now)
	if got != want {
		t.Fatalf("ICS mismatch.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	for i, line := range strings.Split(got, "\r\n") {
		if n := len([]byte(line)); n > 75 {
			t.Errorf("line %d is %d octets, over the RFC 5545 limit: %q", i, n, line)
		}
	}
}

func TestBuildICSNoEvents(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	got := BuildICS("Ziz", nil, loc, time.Now())
	if !strings.HasPrefix(got, "BEGIN:VCALENDAR\r\n") || !strings.HasSuffix(got, "END:VCALENDAR\r\n") {
		t.Fatalf("got:\n%s", got)
	}
	if strings.Contains(got, "VEVENT") {
		t.Fatal("no events means no VEVENT blocks")
	}
}

func TestBuildICSEventWithoutLocation(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, loc)
	got := BuildICS("Ziz", []Event{{ID: "e1", Title: "Созвон", Start: start, End: start.Add(time.Hour)}}, loc, time.Now())
	if strings.Contains(got, "LOCATION:") {
		t.Fatal("event without a location must not emit LOCATION")
	}
	if !strings.Contains(got, "DESCRIPTION:Скоро: Созвон") {
		t.Fatalf("alarm without an address should fall back to a generic reminder:\n%s", got)
	}
}

func TestEscapeText(t *testing.T) {
	cases := map[string]string{
		"a,b":     `a\,b`,
		"a;b":     `a\;b`,
		`a\b`:     `a\\b`,
		"a\nb":    `a\nb`,
		"a\r\nb":  `a\nb`,
		"обычный": "обычный",
	}
	for in, want := range cases {
		if got := escapeText(in); got != want {
			t.Errorf("escapeText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFoldLineShortUnchanged(t *testing.T) {
	s := "SUMMARY:short"
	if got := foldLine(s); got != s {
		t.Fatalf("got %q", got)
	}
}

func TestFoldLineDoesNotSplitUTF8(t *testing.T) {
	long := "DESCRIPTION:" + strings.Repeat("ё", 60) // every rune is 2 bytes
	folded := foldLine(long)
	for _, part := range strings.Split(folded, "\r\n ") {
		if !utf8Valid(part) {
			t.Fatalf("fold produced an invalid UTF-8 fragment: %q", part)
		}
	}
	rejoined := strings.ReplaceAll(folded, "\r\n ", "")
	if rejoined != long {
		t.Fatalf("unfolding should reconstruct the original line:\ngot:  %q\nwant: %q", rejoined, long)
	}
}

func utf8Valid(s string) bool {
	for _, r := range s {
		if r == 0xFFFD {
			return false
		}
	}
	return true
}
