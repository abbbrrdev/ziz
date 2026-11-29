package businessmode

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Numeric responses are checked without consulting the model. An unrecognized
// number is rejected unless it is a valid date/time or occurs in the company
// address. Prices and percentages have separate allowlists to avoid interpreting
// an address, duration or price as an authorized discount.
var priceNumber = regexp.MustCompile(`[0-9]+(?:[\x{00a0}\x{202f} ][0-9]{3})*(?:[.,][0-9]+)?`)
var priceDateTime = regexp.MustCompile(`[0-9]{1,4}[:./-][0-9]{1,2}(?:[./-][0-9]{2,4})?`)
var priceWordDate = regexp.MustCompile(`(?i)[0-9]{1,2}\s+(?:января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря|қаңтар|ақпан|наурыз|сәуір|мамыр|маусым|шілде|тамыз|қыркүйек|қазан|қараша|желтоқсан)`)
var pricePercent = regexp.MustCompile(`(?i)^\s*(?:%|процент(?:а|ов)?|пайыз(?:ы|ға)?|percent(?:age)?|per\s+cent)`)
var pricePercentPrefix = regexp.MustCompile(`%\s*$`)
var priceCurrency = regexp.MustCompile(`(?i)^\s*(?:₸|тг\.?|тенге|теңге|kzt|usd|eur|rub|доллар(?:ов|а)?|рубл(?:ей|я|ь)?|[$€₽])`)
var priceCurrencyPrefix = regexp.MustCompile(`(?i)(?:₸|\$|€|₽|kzt|usd|eur|rub)\s*$`)
var durationUnit = regexp.MustCompile(`(?i)^\s*(?:минут(?:а|ы)?|мин\.?|minute(?:s)?|сағат|минут|час(?:а|ов)?|hour(?:s)?)`)
var separatedDigits = regexp.MustCompile(`[0-9](?:\s+[0-9]){2,}`)
var abbreviatedAmount = regexp.MustCompile(`(?i)[0-9]\s*(?:к|k|тыс|млн|млрд)(?:[^\pL]|$)`)
var zeroPrice = regexp.MustCompile(`(?i)^\s*0(?:[.,]0+)?\s*(?:₸|тг\.?|тенге|теңге|kzt|usd|eur|rub|\$|€|₽)?\s*$`)

func normalizePriceNumber(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", "")
	s = strings.ReplaceAll(s, "\u202f", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.SplitN(s, ".", 2)
	parts[0] = strings.TrimLeft(parts[0], "0")
	if parts[0] == "" {
		parts[0] = "0"
	}
	if len(parts) == 2 {
		parts[1] = strings.TrimRight(parts[1], "0")
		if parts[1] != "" {
			return parts[0] + "." + parts[1]
		}
	}
	return parts[0]
}
func priceSetAdd(dst map[string]bool, s string, percentages bool) {
	for _, loc := range priceNumber.FindAllStringIndex(s, -1) {
		after := s[loc[1]:]
		isPercent := pricePercent.MatchString(after) || pricePercentPrefix.MatchString(s[:loc[0]])
		if percentages == isPercent {
			dst[normalizePriceNumber(s[loc[0]:loc[1]])] = true
		}
	}
}
func priceCurrencyCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.Contains(s, "₸"), strings.HasPrefix(s, "тг"), strings.HasPrefix(s, "тенге"), strings.HasPrefix(s, "теңге"), strings.HasPrefix(s, "kzt"):
		return "KZT"
	case strings.Contains(s, "$"), strings.HasPrefix(s, "usd"), strings.HasPrefix(s, "доллар"):
		return "USD"
	case strings.Contains(s, "€"), strings.HasPrefix(s, "eur"):
		return "EUR"
	case strings.Contains(s, "₽"), strings.HasPrefix(s, "rub"), strings.HasPrefix(s, "рубл"):
		return "RUB"
	}
	return ""
}
func currencyAt(text string, start, end int) string {
	if m := priceCurrency.FindString(text[end:]); m != "" {
		return priceCurrencyCode(m)
	}
	return priceCurrencyCode(priceCurrencyPrefix.FindString(text[:start]))
}
func addCurrencies(dst map[string]bool, text string) {
	for _, loc := range priceNumber.FindAllStringIndex(text, -1) {
		cur := currencyAt(text, loc[0], loc[1])
		if cur != "" {
			dst[normalizePriceNumber(text[loc[0]:loc[1]])+"/"+cur] = true
		}
	}
}
func maskDateTime(text string) string {
	b := []byte(text)
	for _, re := range []*regexp.Regexp{priceDateTime, priceWordDate} {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			if pricePercent.MatchString(text[loc[1]:]) || pricePercentPrefix.MatchString(text[:loc[0]]) || priceCurrency.MatchString(text[loc[1]:]) || priceCurrencyPrefix.MatchString(text[:loc[0]]) {
				continue
			}
			if validDateTime(text[loc[0]:loc[1]]) {
				for i := loc[0]; i < loc[1]; i++ {
					if b[i] >= '0' && b[i] <= '9' {
						b[i] = ' '
					}
				}
			}
		}
	}
	return string(b)
}
func validDateTime(s string) bool {
	// Named month patterns already restrict the month; require a plausible day.
	if strings.ContainsAny(s, " абвгдеёжзийклмнопрстуфхцчшщыэюяәғқңөұүһі") {
		n := priceNumber.FindString(s)
		return numericRange(n, 1, 31)
	}
	sep := ":"
	if !strings.Contains(s, sep) {
		if strings.Contains(s, ".") {
			sep = "."
		} else if strings.Contains(s, "/") {
			sep = "/"
		} else {
			sep = "-"
		}
	}
	parts := strings.Split(s, sep)
	if len(parts) < 2 || len(parts) > 3 {
		return false
	}
	if sep == ":" {
		return len(parts) == 2 && numericRange(parts[0], 0, 23) && numericRange(parts[1], 0, 59)
	}
	if len(parts) == 2 {
		// A bare 10.5 is ambiguous with a price. Refuse to classify it as a date.
		return false
	}
	if len(parts[0]) == 4 {
		return numericRange(parts[0], 1900, 2200) && numericRange(parts[1], 1, 12) && numericRange(parts[2], 1, 31)
	}
	return numericRange(parts[0], 1, 31) && numericRange(parts[1], 1, 12) && numericRange(parts[2], 0, 2200)
}
func numericRange(s string, min, max int) bool {
	if s == "" {
		return false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
		if n > max {
			return false
		}
	}
	return n >= min
}

// PriceReplyAllowed returns false when a response contains an amount, percent or
// ambiguous numeric claim absent from the owner's profile. A false result must
// suppress the response and trigger a handoff to a human administrator.
func PriceReplyAllowed(p Profile, reply string) bool {
	if separatedDigits.MatchString(reply) || abbreviatedAmount.MatchString(reply) {
		return false
	}
	for _, r := range reply {
		// Avoid invisible separators and numerals from other scripts bypassing
		// the ASCII numeric tokenizer.
		if unicode.Is(unicode.Cf, r) || (unicode.IsDigit(r) && (r < '0' || r > '9')) {
			return false
		}
	}
	amounts, durations, currencies := map[string]bool{}, map[string]bool{}, map[string]bool{}
	matchedServices := 0
	freeService := false
	for _, s := range p.Services {
		if containsService(reply, s.Name) {
			matchedServices++
			freeService = zeroPrice.MatchString(s.Price)
			priceSetAdd(amounts, s.Price, false)
			addCurrencies(currencies, s.Price)
		}
		if s.DurationMinutes > 0 {
			durations[normalizePriceNumber(intString(s.DurationMinutes))] = true
		}
	}
	lower := strings.ToLower(reply)
	// Free-form discount promises are ambiguous even when their amount equals
	// some other service price. Escalate them rather than infer permission.
	for _, term := range []string{"скид", "уцен", "дешевле", "снижени", "discount", "rebate", "off sale", "жеңілдік", "жеңілдет", "арзан", "жеңілдiк"} {
		if strings.Contains(lower, term) {
			return false
		}
	}
	// Numeric words and free-service promises cannot be resolved reliably from
	// free text. Require an explicit owner-approved phrase instead.
	for _, term := range []string{"бесплатн", "даром", "free", "тегін"} {
		if strings.Contains(lower, term) && (matchedServices != 1 || !freeService) {
			return false
		}
	}
	for _, term := range []string{"тысяч", "thousand", "мың", "половин", "полтор", "half price", "half off", "жарты", "жарым"} {
		if strings.Contains(lower, term) {
			return false
		}
	}
	if strings.Contains(lower, "процент") || strings.Contains(lower, "пайыз") || strings.Contains(lower, "percent") || strings.Contains(lower, "per cent") {
		return false
	}
	// Written-out quantities are ambiguous without structured data.
	{
		words := strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
		for _, word := range words {
			for _, term := range []string{"ноль", "нуль", "zero", "нөл", "один", "одна", "два", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять", "десять", "двадцать", "тридцать", "сорок", "пятьдесят", "сто", "двести", "триста", "четыреста", "пятьсот", "шестьсот", "семьсот", "восемьсот", "девятьсот", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "twenty", "fifty", "жүз", "бір", "екі", "үш", "төрт", "бес", "алты", "жеті", "сегіз", "тоғыз", "он", "елу"} {
				if word == term || (term == "жүз" && strings.HasPrefix(word, term)) || (strings.HasPrefix(word, term) && kazakhNumberSuffix(strings.TrimPrefix(word, term))) {
					return false
				}
			}
		}
	}
	text := reply
	if p.Address != "" {
		text = strings.ReplaceAll(text, p.Address, "")
	}
	text = maskDateTime(text)
	for _, loc := range priceNumber.FindAllStringIndex(text, -1) {
		if loc[0] > 0 && text[loc[0]-1] == '-' {
			return false
		}
		value := normalizePriceNumber(text[loc[0]:loc[1]])
		after := text[loc[1]:]
		switch {
		case pricePercent.MatchString(after) || pricePercentPrefix.MatchString(text[:loc[0]]):
			return false
		case durationUnit.MatchString(after):
			if !durations[value] {
				return false
			}
		default:
			if matchedServices != 1 || !amounts[value] || (value == "0" && !freeService) {
				return false
			}
			if cur := currencyAt(text, loc[0], loc[1]); cur != "" && !currencies[value+"/"+cur] {
				return false
			}
		}
	}
	return true
}

func kazakhNumberSuffix(s string) bool {
	switch s {
	case "ге", "ке", "ға", "қа", "ден", "тен", "дан", "тан", "дің", "тің", "дың", "тың", "мен", "бен", "пен":
		return true
	}
	return false
}
func intString(v int) string {
	if v == 0 {
		return "0"
	}
	var b [24]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// containsService requires the complete configured service name, not a prefix
// or substring of a different word.
func containsService(text, name string) bool {
	text, name = strings.ToLower(text), strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	for offset := 0; offset < len(text); {
		i := strings.Index(text[offset:], name)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(name)
		before, after := rune(0), rune(0)
		if i > 0 {
			before, _ = utf8.DecodeLastRuneInString(text[:i])
		}
		if end < len(text) {
			after, _ = utf8.DecodeRuneInString(text[end:])
		}
		if !unicode.IsLetter(before) && !unicode.IsDigit(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
			return true
		}
		offset = i + 1
	}
	return false
}
