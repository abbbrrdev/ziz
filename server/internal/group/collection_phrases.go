package group

import (
	"regexp"
	"strings"
)

var collectionSentAmount = regexp.MustCompile(`^(я )?(отправил|отправила|перевел|перевёл|перевела|скинул|скинула|sent|i sent|жібердім|аудардым) [0-9]{1,7}(к|k| тыс| тысяч| тг| тенге)?$`)

// IsCollectionSelfReport recognizes only complete, unambiguous short claims.
// A declaration is recorded as a claim, never proof that money arrived.
func IsCollectionSelfReport(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimSpace(strings.TrimRight(text, ".!"))
	for _, prefix := range []string{"готово, ", "done, ", "дайын, "} {
		text = strings.TrimPrefix(text, prefix)
	}
	if collectionSentAmount.MatchString(text) {
		return true
	}
	switch text {
	case "скинул", "скинула", "я скинул", "я скинула", "перевёл", "перевел", "перевела", "я перевёл", "я перевел", "я перевела", "оплатил", "оплатила", "я оплатил", "я оплатила", "отправил", "отправила", "я отправил", "я отправила",
		"аудардым", "мен аудардым", "жібердім", "мен жібердім", "төледім", "мен төледім",
		"sent", "i sent", "paid", "i paid", "transferred", "i transferred":
		return true
	}
	return false
}
