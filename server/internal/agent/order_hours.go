package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// hoursRange matches "10:00–22:00", "09.00-21.00", "10:00 — 02:00".
var hoursRange = regexp.MustCompile(`(\d{1,2})[:.](\d{2})\s*[–\-—]\s*(\d{1,2})[:.](\d{2})`)

// hoursUnknownNote is what the person hears when the venue has no hours.
const hoursUnknownNote = "часы работы не нашёл, уточню при заказе"

// checkOrderHours compares an order time ("HH:MM") with a venue's hours as
// find_places gives them (2GIS "10:00–22:00", "круглосуточно", "сегодня
// выходной", or OSM's raw "Mo-Su 09:00-21:00"). closed is the ready answer
// for the person when the time is outside the hours; unknown is true when
// the hours are missing or unreadable — the order goes on with a warning.
func checkOrderHours(hours, at string) (closed string, unknown bool) {
	t, ok := parseClock(at)
	if !ok {
		return "", false // no time — nothing to check
	}
	h := strings.ToLower(strings.TrimSpace(hours))
	switch {
	case h == "":
		return "", true
	case strings.Contains(h, "круглосуточно") || strings.Contains(h, "24/7") || strings.Contains(h, "24 часа"):
		return "", false
	case strings.Contains(h, "выходной") || strings.Contains(h, "закрыт"):
		return fmt.Sprintf("В %s они закрыты (%s). Выбрать другое время?", at, strings.TrimSpace(hours)), false
	}
	ranges := hoursRange.FindAllStringSubmatch(h, -1)
	if len(ranges) == 0 {
		return "", true
	}
	var spans []string
	for _, m := range ranges {
		from, ok1 := parseClock(m[1] + ":" + m[2])
		to, ok2 := parseClock(m[3] + ":" + m[4])
		if !ok1 || !ok2 {
			return "", true
		}
		if to <= from { // past midnight: 10:00–02:00
			to += 24 * 60
		}
		if (t >= from && t < to) || (t+24*60 >= from && t+24*60 < to) {
			return "", false
		}
		spans = append(spans, m[0])
	}
	if len(ranges) == 1 {
		m := ranges[0]
		from, _ := parseClock(m[1] + ":" + m[2])
		if t < from && t >= 5*60 {
			return fmt.Sprintf("В %s они ещё закрыты (открываются в %s:%s). Выбрать другое время?", at, pad2(m[1]), m[2]), false
		}
		return fmt.Sprintf("В %s они закрыты (работают до %s:%s). Выбрать другое время?", at, pad2(m[3]), m[4]), false
	}
	return fmt.Sprintf("В %s они закрыты (часы работы: %s). Выбрать другое время?", at, strings.Join(spans, ", ")), false
}

// parseClock turns "HH:MM" (or "H.MM", "24:00") into minutes since midnight.
func parseClock(s string) (int, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ".", ":"))
	hh, mm, ok := strings.Cut(s, ":")
	if !ok {
		return 0, false
	}
	h, err1 := strconv.Atoi(hh)
	m, err2 := strconv.Atoi(mm)
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m != 0) {
		return 0, false
	}
	return h*60 + m, true
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

// hoursGate runs before a contact/call confirmation card for an order at a
// time: a closed venue blocks the card with a ready answer, missing hours
// add a short warning to the card.
func hoursGate(in json.RawMessage) (suffix string, err error) {
	var p struct{ Time, Hours string }
	if json.Unmarshal(in, &p) != nil {
		return "", nil
	}
	closed, unknown := checkOrderHours(p.Hours, p.Time)
	if closed != "" {
		return "", errors.New("[internal note — reply in the user's language] the venue is closed at that time; no confirmation card was shown. Tell the person exactly: «" + closed + "»")
	}
	if unknown {
		return " (" + hoursUnknownNote + ")", nil
	}
	return "", nil
}

// orderTimeSchema is the pair of optional fields contact_business and
// call_business take for an order or booking at a specific time.
const orderTimeSchema = `"time":{"type":"string","description":"HH:MM, если заказ/бронь на время — сервер сверит с часами работы"},"hours":{"type":"string","description":"поле hours места из find_places, как есть"}`

// OrderHoursCheck is checkOrderHours for internal/app (a branch chosen for
// an order_branches order): closed is the ready answer, unknown — no hours.
func OrderHoursCheck(hours, at string) (closed string, unknown bool) { return checkOrderHours(hours, at) }
