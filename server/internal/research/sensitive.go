package research

import "strings"

// sensitiveKeywords flags topics where задача 34 requires a closing
// disclaimer line ("это не консультация специалиста") — медицина/юриспруденция/
// финансы. Heuristic, not ML; same style as internal/docgenai.IsFactualTopic.
var sensitiveKeywords = []string{
	"здоров", "болен", "болезн", "лекарств", "симптом", "диагноз", "врач", "лечени", "медицин",
	"юрист", "закон", "суд", "договор", "иск", "право", "адвокат",
	"кредит", "ипотек", "налог", "инвестиц", "банк", "страхов", "пенси",
	"health", "medical", "legal", "lawsuit", "tax", "mortgage", "invest",
}

// IsSensitiveTopic is exported so internal/app can decide anything topic-
// dependent (e.g. logging) without duplicating the keyword list.
func IsSensitiveTopic(topic, details string) bool {
	text := strings.ToLower(topic + " " + details)
	for _, kw := range sensitiveKeywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}
