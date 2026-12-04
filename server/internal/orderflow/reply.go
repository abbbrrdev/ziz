package orderflow

import (
	"regexp"
	"strings"
)

// ReplyKind is what a venue's message means for the order.
type ReplyKind string

const (
	ReplyConfirmed  ReplyKind = "confirmed"
	ReplyQuestion   ReplyKind = "question"
	ReplyDeclined   ReplyKind = "declined"
	ReplyPrepayment ReplyKind = "prepayment"
	ReplyOther      ReplyKind = "other" // unclear — the model reads it
)

// Reply is a venue message read by Classify.
type Reply struct {
	Kind     ReplyKind
	Amount   string // «5 000 ₸» for a prepayment, when written
	Personal bool   // a question asking for the person's own data (phone)
}

var (
	prepaymentWords = []string{"предоплат", "аванс", "kaspi", "каспи", "реквизит", "переведите", "перевод на", "оплатите", "внесите", "алдын ала", "төлем", "задаток"}
	declinedWords   = []string{"не можем", "не сможем", "не получится", "нет возможности", "не принимаем", "не делаем", "не успеем", "нет в наличии", "закончил", "к сожалению", "всё занято", "все занято", "мест нет", "отказ", "мүмкін емес", "жасай алмаймыз", "қабылдамаймыз"}
	questionStarts  = []string{"какую", "какой", "какая", "какие", "каким", "когда", "во сколько", "на какое", "на какую", "уточните", "подскажите", "напишите", "скажите", "сколько", "кандай", "қандай", "қашан"}
	confirmedWords  = []string{"подтвержд", "принят", "приняли", "оформил", "записал", "будет готов", "ждём вас", "ждем вас", "договорились", "забронир", "можем", "сможем", "можно", "хорошо", "без проблем", "да,", "қабылдадық", "дайын болады", "жарайды", "болады"}
	personalWords   = []string{"телефон", "номер для связи", "ваш номер", "контакт", "номер телефона", "как с вами связаться", "нөміріңіз", "байланыс"}
	amountRe        = regexp.MustCompile(`(\d[\d\s  ]{0,9}\d|\d)\s*(₸|тг|тенге|тңг|kzt|kzт)`)
	bareAmountRe    = regexp.MustCompile(`\b(\d{1,3}(?:[\s  ]\d{3})+|\d{4,7})\b`)
)

// Classify reads a venue's message. The order matters: a prepayment or a
// refusal outranks a question («к сожалению не сможем, может на 19:00?»
// is still a refusal of the asked time), and a question outranks a
// confirmation («Да, можем. Какую надпись?» needs an answer first).
func Classify(text string) Reply {
	t := strings.ToLower(strings.TrimSpace(text))
	if t == "" {
		return Reply{Kind: ReplyOther}
	}
	switch {
	case hasAny(t, prepaymentWords):
		return Reply{Kind: ReplyPrepayment, Amount: Amount(text)}
	case hasAny(t, declinedWords):
		return Reply{Kind: ReplyDeclined}
	case strings.Contains(t, "?") || startsAny(t, questionStarts):
		return Reply{Kind: ReplyQuestion, Personal: hasAny(t, personalWords)}
	case hasAny(t, confirmedWords):
		return Reply{Kind: ReplyConfirmed}
	}
	return Reply{Kind: ReplyOther}
}

// Amount finds «5000 тг», «5 000 ₸» or a bare «5000» and prints it as «5 000 ₸».
func Amount(text string) string {
	t := strings.ToLower(text)
	raw := ""
	if m := amountRe.FindStringSubmatch(t); m != nil {
		raw = m[1]
	} else if m := bareAmountRe.FindStringSubmatch(t); m != nil {
		raw = m[1]
	}
	var digits []byte
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, byte(r))
		}
	}
	if len(digits) == 0 || len(digits) > 8 {
		return ""
	}
	var out []byte
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, d)
	}
	return string(out) + " ₸"
}

func hasAny(t string, words []string) bool {
	for _, w := range words {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

func startsAny(t string, words []string) bool {
	for _, sentence := range strings.FieldsFunc(t, func(r rune) bool { return r == '.' || r == '!' || r == '\n' }) {
		sentence = strings.TrimSpace(sentence)
		for _, w := range words {
			if strings.HasPrefix(sentence, w) {
				return true
			}
		}
	}
	return false
}

var clockRe = regexp.MustCompile(`(?:^|[^\d])([01]?\d|2[0-3])[:.]([0-5]\d)(?:$|[^\d])`)
var hourRe = regexp.MustCompile(`(?:^|\s)(?:в|к)\s+([01]?\d|2[0-3])(\s*(?:час|ч)|\s*$|[\s,.!]+\p{L}*)`)

// ParseTime finds a pickup time in the author's message: «18:00», «в 18»,
// «давайте к 17.30». "" when there is none.
func ParseTime(text string) string {
	t := strings.ToLower(text)
	if m := clockRe.FindStringSubmatch(t); m != nil {
		return pad2(m[1]) + ":" + m[2]
	}
	if m := hourRe.FindStringSubmatch(t); m != nil && !isMonth(strings.TrimLeft(m[2], " ,.!")) {
		return pad2(m[1]) + ":00"
	}
	return ""
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func isMonth(word string) bool {
	for _, m := range []string{"янв", "фев", "мар", "апр", "мая", "май", "июн", "июл", "авг", "сен", "окт", "ноя", "дек", "числ"} {
		if strings.HasPrefix(word, m) {
			return true
		}
	}
	return false
}
