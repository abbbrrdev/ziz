package businessmode

import (
	"fmt"
	"github.com/rauan/ziz/internal/i18n"
	"regexp"
	"strconv"
	"strings"
)

var changePriceRE = regexp.MustCompile(`(?i)^\s*измени\s+цену\s+(.+?)\s+на\s+(\d+)\s*(?:₸|тг|тенге)?[.!]?\s*$`)

// Command handles explicit owner profile commands. Connection must be resolved
// from the authenticated Telegram Business connection, not from message text.
func (s *Setup) Command(owner int64, connection, text string, langs ...string) (string, bool, error) {
	lang := flowLang(langs)
	t := strings.ToLower(strings.TrimSpace(strings.Trim(text, ".! ")))
	switch t {
	case "профильді көрсет", "show profile":
		t = "покажи профиль"
	case "клиенттерге ziz өшір", "disable ziz for customers":
		t = "выключи ziz для клиентов"
	case "клиенттерге ziz қос", "enable ziz for customers":
		t = "включи ziz для клиентов"
	}
	match := changePriceRE.FindStringSubmatch(text)
	if t != "покажи профиль" && t != "выключи ziz для клиентов" && t != "включи ziz для клиентов" && match == nil {
		return "", false, nil
	}
	p, ok := s.profiles.Get(owner, connection)
	if !ok {
		return i18n.T(lang, "business_flow.profile_missing"), true, nil
	}
	switch t {
	case "покажи профиль":
		return RenderProfile(p, lang), true, nil
	case "выключи ziz для клиентов":
		p.Disabled = true
	case "включи ziz для клиентов":
		p.Disabled = false
	default:
		price, err := strconv.Atoi(match[2])
		if err != nil || price < 0 || price > 100000000 {
			return i18n.T(lang, "business_flow.price_numeric"), true, nil
		}
		found := -1
		for i, v := range p.Services {
			if matchesService(v.Name, match[1]) {
				if found >= 0 {
					return i18n.T(lang, "business_flow.price_ambiguous"), true, nil
				}
				found = i
			}
		}
		if found < 0 {
			return i18n.T(lang, "business_flow.price_missing"), true, nil
		}
		p.Services[found].Price = fmt.Sprintf("%d ₸", price)
	}
	if err := s.profiles.Put(owner, p); err != nil {
		return "", true, err
	}
	switch t {
	case "выключи ziz для клиентов":
		return i18n.T(lang, "business_flow.profile_disabled"), true, nil
	case "включи ziz для клиентов":
		return i18n.T(lang, "business_flow.profile_enabled"), true, nil
	}
	return i18n.T(lang, "business_flow.price_updated"), true, nil
}
func matchesService(name, query string) bool {
	a, b := []rune(strings.ToLower(strings.TrimSpace(name))), []rune(strings.ToLower(strings.TrimSpace(query)))
	if string(a) == string(b) {
		return true
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i >= 4 && i >= n-1
}
