package businessmode

import "strings"

// ExplicitHuman recognizes direct requests and complaints independently of a model.
func ExplicitHuman(text string) bool {
	t := strings.ToLower(text)
	for _, word := range []string{"администратор", "админ", "живой человек", "живого человека", "живым человеком", "менеджер", "оператор", "жалоб", "жалуюсь", "претенз", "недовол", "конфликт", "испортили", "ужасный сервис", "әкімші", "админ", "менеджер", "оператор", "шағым", "наразымын", "адаммен сөйлес", "тірі адам", "human", "real person", "live person", "administrator", "admin", "manager", "operator", "complain", "complaint", "dissatisfied"} {
		if strings.Contains(t, word) {
			return true
		}
	}
	return false
}
