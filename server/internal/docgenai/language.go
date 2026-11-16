package docgenai

import "strings"

// kazakhLetters appear in Kazakh Cyrillic but not in Russian — their
// presence is a reliable signal even in a short topic string.
const kazakhLetters = "әғқңөұүhі"

// detectLanguage picks ru/kk/en from topic+details when the caller did not
// pass an explicit language — задача 30b: "язык запроса пользователя или
// указанный в details". Only the main model actually knows the chat's
// language; this is a best-effort fallback for when it did not say.
func detectLanguage(explicit, topic, details string) string {
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case "ru", "kk", "en":
		return strings.ToLower(strings.TrimSpace(explicit))
	}
	text := strings.ToLower(topic + " " + details)
	for _, r := range text {
		if strings.ContainsRune(kazakhLetters, r) {
			return "kk"
		}
	}
	for _, r := range text {
		if r >= 'а' && r <= 'я' || r == 'ё' {
			return "ru"
		}
	}
	return "en"
}

// languageName is the human-readable instruction fragment for prompts.
func languageName(lang string) string {
	switch lang {
	case "kk":
		return "казахском"
	case "en":
		return "английском"
	default:
		return "русском"
	}
}
