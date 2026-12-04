package agent

import "strings"

// duplicateBubble only suppresses consecutive repeated text or short, generic
// search-failure messages. It never compares replies across user turns.
func duplicateBubble(previous, current string) bool {
	p, c := strings.ToLower(strings.TrimSpace(previous)), strings.ToLower(strings.TrimSpace(current))
	if p == c {
		return true
	}
	return searchFailure(p) && searchFailure(c) && len([]rune(c)) <= 120 &&
		(strings.Contains(c, "попробовать") || strings.Contains(c, "попробую") || strings.Contains(c, "поискать"))
}

func searchFailure(s string) bool {
	for _, phrase := range []string{"не нашёл", "не нашла", "ничего не наш", "не удалось найти", "не получилось найти", "ничего не найдено"} {
		if strings.Contains(s, phrase) {
			return true
		}
	}
	return false
}

// trimSearchRetryQuestion removes only a trailing permission request following
// a stated search failure; questions asking for missing details are preserved.
func trimSearchRetryQuestion(s string) string {
	lower := strings.ToLower(s)
	if !searchFailure(lower) || !strings.HasSuffix(strings.TrimSpace(lower), "?") {
		return s
	}
	for _, marker := range []string{"попробовать поискать", "попробовать поиск", "хочешь, я поищу", "хочешь, поищу", "хочешь, попробую поискать"} {
		i := strings.LastIndex(lower, marker)
		if i < 0 {
			continue
		}
		runes := []rune(s)
		prefix := strings.TrimSpace(string(runes[:len([]rune(lower[:i]))]))
		if strings.HasSuffix(prefix, ".") || strings.HasSuffix(prefix, "!") || strings.HasSuffix(prefix, "?") {
			return prefix
		}
	}
	return s
}
