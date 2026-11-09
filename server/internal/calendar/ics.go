package calendar

import (
	"fmt"
	"strings"
	"time"
)

// LeaveLead is how long before an event with an address the "time to leave"
// alarm (and the paired chat reminder, see internal/agent) fires. No traffic
// estimate — just a fixed default, per docs/tasks/02-calendar.md.
const LeaveLead = 30 * time.Minute

// BuildICS renders events as an RFC 5545 calendar feed, with a VTIMEZONE
// block for loc (a single fixed offset — Asia/Almaty has had no DST since
// Kazakhstan's 2024 time zone unification, which keeps this simple and still
// correct) and a VALARM per event. now is used for DTSTAMP and to read loc's
// current offset; pass a fixed time in tests for a reproducible feed.
func BuildICS(calName string, events []Event, loc *time.Location, now time.Time) string {
	var b strings.Builder
	write := func(line string) { b.WriteString(foldLine(line)); b.WriteString("\r\n") }

	write("BEGIN:VCALENDAR")
	write("VERSION:2.0")
	write("PRODID:-//Ziz//Calendar//RU")
	write("CALSCALE:GREGORIAN")
	write("METHOD:PUBLISH")
	write("X-WR-CALNAME:" + escapeText(calName))
	write("X-WR-TIMEZONE:" + loc.String())
	writeTimezone(write, loc, now)
	for _, e := range events {
		writeEvent(write, e, loc, now)
	}
	write("END:VCALENDAR")
	return b.String()
}

func writeTimezone(write func(string), loc *time.Location, now time.Time) {
	name, offSec := now.In(loc).Zone()
	off := formatUTCOffset(offSec)
	write("BEGIN:VTIMEZONE")
	write("TZID:" + loc.String())
	write("BEGIN:STANDARD")
	write("DTSTART:19700101T000000")
	write("TZOFFSETFROM:" + off)
	write("TZOFFSETTO:" + off)
	write("TZNAME:" + name)
	write("END:STANDARD")
	write("END:VTIMEZONE")
}

func writeEvent(write func(string), e Event, loc *time.Location, now time.Time) {
	write("BEGIN:VEVENT")
	write("UID:" + e.ID + "@ziz")
	write("DTSTAMP:" + now.UTC().Format("20060102T150405Z"))
	write(fmt.Sprintf("DTSTART;TZID=%s:%s", loc.String(), e.Start.In(loc).Format("20060102T150405")))
	write(fmt.Sprintf("DTEND;TZID=%s:%s", loc.String(), e.End.In(loc).Format("20060102T150405")))
	write("SUMMARY:" + escapeText(e.Title))
	if e.Location != "" {
		write("LOCATION:" + escapeText(e.Location))
	}
	if e.Notes != "" {
		write("DESCRIPTION:" + escapeText(e.Notes))
	}
	write("BEGIN:VALARM")
	write("ACTION:DISPLAY")
	if e.Location != "" {
		write("DESCRIPTION:" + escapeText("Пора выезжать — "+e.Title+", "+e.Location))
	} else {
		write("DESCRIPTION:" + escapeText("Скоро: "+e.Title))
	}
	write(fmt.Sprintf("TRIGGER:-PT%dM", int(LeaveLead.Minutes())))
	write("END:VALARM")
	write("END:VEVENT")
}

// formatUTCOffset renders seconds-east-of-UTC as RFC 5545's UTC-OFFSET value
// ("+0500", "-0330"); it never emits ±0000 (RFC forbids "-0000" and prefers "+0000").
func formatUTCOffset(sec int) string {
	sign := "+"
	if sec < 0 {
		sign, sec = "-", -sec
	}
	return fmt.Sprintf("%s%02d%02d", sign, sec/3600, (sec%3600)/60)
}

// escapeText escapes a TEXT value per RFC 5545 §3.3.11: backslash, comma,
// semicolon and newlines.
func escapeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case ';':
			b.WriteString(`\;`)
		case ',':
			b.WriteString(`\,`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldLine wraps a content line at 75 octets per RFC 5545 §3.1, continuation
// lines prefixed with a single space, never splitting a UTF-8 sequence.
func foldLine(s string) string {
	const maxFirst, maxCont = 75, 74 // continuation reserves 1 octet for the leading space
	b := []byte(s)
	if len(b) <= maxFirst {
		return s
	}
	var out []byte
	limit := maxFirst
	for len(b) > limit {
		cut := limit
		for cut > 0 && isUTF8Continuation(b[cut]) {
			cut--
		}
		out = append(out, b[:cut]...)
		out = append(out, '\r', '\n', ' ')
		b = b[cut:]
		limit = maxCont
	}
	out = append(out, b...)
	return string(out)
}

func isUTF8Continuation(c byte) bool { return c&0xC0 == 0x80 }
