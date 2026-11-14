package app

import (
	"strings"
	"unicode"
)

// photoReferenceText is deliberately conservative: only a message that
// points at a picture may wait the short 8-second text→photo window. Every
// other message continues through the normal dispatcher immediately.
func photoReferenceText(text string) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	if strings.Contains(normalized, "на фото") || strings.Contains(normalized, "где купить") || strings.Contains(normalized, "что это") {
		return true
	}
	for _, word := range strings.FieldsFunc(normalized, func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch word {
		case "такую", "такой", "это", "этот", "вот":
			return true
		}
	}
	return false
}
