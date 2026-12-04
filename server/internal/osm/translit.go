package osm

import (
	"regexp"
	"strings"
)

// namePatterns expands a partial name in either script. Overpass uses the same
// alternatives as the local matcher, so fallback does not change semantics.
func namePatterns(word string) []string {
	patterns := []string{namePattern(word)}
	var converted string
	if strings.ContainsAny(word, "абвгдеёжзийклмнопрстуфхцчшщыэюяәғқңөұүһі") {
		converted = cyrToLatin.Replace(word)
	} else {
		converted = latinToCyr.Replace(word)
	}
	if converted != word {
		patterns = append(patterns, namePattern(converted))
	}
	return patterns
}

// Allow separators in either spelling, including TapTatti / Тәп-Тәтті.
func namePattern(word string) string {
	var parts []string
	for _, r := range word {
		if r != '-' {
			switch r {
			case 'а', 'ә':
				parts = append(parts, "[аә]")
			case 'и', 'і':
				parts = append(parts, "[иі]")
			default:
				parts = append(parts, regexp.QuoteMeta(string(r)))
			}
		}
	}
	return strings.Join(parts, "[- ]?")
}

var cyrToLatin = strings.NewReplacer(
	"ә", "a", "ғ", "g", "қ", "k", "ң", "n", "ө", "o", "ұ", "u", "ү", "u", "һ", "h", "і", "i",
	"щ", "shch", "ш", "sh", "ч", "ch", "ж", "zh", "х", "kh", "ц", "ts", "ю", "yu", "я", "ya", "ё", "yo",
	"а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "е", "e", "з", "z", "и", "i", "й", "i", "к", "k", "л", "l", "м", "m", "н", "n", "о", "o", "п", "p", "р", "r", "с", "s", "т", "t", "у", "u", "ф", "f", "ы", "y", "э", "e", "ь", "", "ъ", "",
)
var latinToCyr = strings.NewReplacer(
	"shch", "щ", "sh", "ш", "ch", "ч", "zh", "ж", "kh", "х", "ts", "ц", "yu", "ю", "ya", "я", "yo", "ё",
	"a", "а", "b", "б", "v", "в", "g", "г", "d", "д", "e", "е", "z", "з", "i", "и", "j", "й", "k", "к", "l", "л", "m", "м", "n", "н", "o", "о", "p", "п", "r", "р", "s", "с", "t", "т", "u", "у", "f", "ф", "y", "ы",
)
