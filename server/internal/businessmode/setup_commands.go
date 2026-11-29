package businessmode

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var changePriceRE = regexp.MustCompile(`(?i)^\s*измени\s+цену\s+(.+?)\s+на\s+(\d+)\s*(?:₸|тг|тенге)?[.!]?\s*$`)

// Command handles explicit owner profile commands. Connection must be resolved
// from the authenticated Telegram Business connection, not from message text.
func (s *Setup) Command(owner int64, connection, text string) (string, bool, error) {
	t := strings.ToLower(strings.TrimSpace(strings.Trim(text, ".! ")))
	match := changePriceRE.FindStringSubmatch(text)
	if t != "покажи профиль" && t != "выключи ziz для клиентов" && t != "включи ziz для клиентов" && match == nil {
		return "", false, nil
	}
	p, ok := s.profiles.Get(owner, connection)
	if !ok {
		return "Профиль компании ещё не настроен.", true, nil
	}
	switch t {
	case "покажи профиль":
		return RenderProfile(p), true, nil
	case "выключи ziz для клиентов":
		p.Disabled = true
	case "включи ziz для клиентов":
		p.Disabled = false
	default:
		price, err := strconv.Atoi(match[2])
		if err != nil || price < 0 || price > 100000000 {
			return "Укажите цену числом.", true, nil
		}
		found := -1
		for i, v := range p.Services {
			if matchesService(v.Name, match[1]) {
				if found >= 0 {
					return "Нашёл несколько услуг. Укажите точное название.", true, nil
				}
				found = i
			}
		}
		if found < 0 {
			return "Не нашёл такую услугу в профиле.", true, nil
		}
		p.Services[found].Price = fmt.Sprintf("%d ₸", price)
	}
	if err := s.profiles.Put(owner, p); err != nil {
		return "", true, err
	}
	switch t {
	case "выключи ziz для клиентов":
		return "Выключил ответы клиентам.", true, nil
	case "включи ziz для клиентов":
		return "Включил ответы клиентам.", true, nil
	}
	return "Цену обновил.", true, nil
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
