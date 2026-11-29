// Package livecalls contains fail-closed primitives for filtered calls.
// These primitives do not themselves place calls or authorize speech.
package livecalls

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Intent string

const (
	Continue       Intent = "continue"
	ConfirmBooking Intent = "confirm_booking"
	NeedOwner      Intent = "need_owner"
	End            Intent = "end"
)

type Booking struct {
	Kind            string `json:"kind,omitempty"` // empty means restaurant table
	DurationMinutes int    `json:"duration_minutes,omitempty"`
	Date            string `json:"date"`
	Time            string `json:"time"`
	People          int    `json:"people"`
	Name            string `json:"name"`
	Phone           string `json:"phone,omitempty"`
	PhoneConsent    bool   `json:"phone_consent,omitempty"`
}
type Details struct {
	Kind            string `json:"kind,omitempty"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
	Date            string `json:"date"`
	Time            string `json:"time"`
	People          int    `json:"people"`
	Name            string `json:"name"`
	Phone           string `json:"phone,omitempty"`
}
type Proposal struct {
	Say     string  `json:"say"`
	Intent  Intent  `json:"intent"`
	Details Details `json:"details"`
}
type Decision struct {
	Intent Intent
	Say    string
	Reason string
}

func Hold(lang string) string {
	if lang == "kk" {
		return "Бір сәт, клиенттен нақтылап алайын."
	}
	return "Секунду, уточню у клиента."
}
func Goodbye(lang string) string {
	if lang == "kk" {
		return "Жақын арада қайта хабарласамын, рақмет."
	}
	return "Я перезвоню вам в ближайшее время, спасибо."
}
func Robot(lang string) string {
	if lang == "kk" {
		return "Иә, мен Ziz жасанды интеллект көмекшісімін."
	}
	return "Да, я ИИ-ассистент Ziz."
}
func Greeting(lang, name string) string {
	if !validName(name) {
		return ""
	}
	if lang == "kk" {
		return "Сәлеметсіз бе, мен Ziz жасанды интеллект көмекшісімін, клиент " + name + " өтініші бойынша хабарласып тұрмын."
	}
	return "Здравствуйте, это ИИ-ассистент Ziz, звоню по просьбе клиента " + name + "."
}

// BookingRequest contains only the exact server-approved fields. It never
// includes a phone number; disclosure requires a separate consent path.
func BookingRequest(lang string, b Booking) string {
	if !validBooking(b) {
		return ""
	}
	if b.Kind != "" {
		if lang == "kk" {
			return fmt.Sprintf("%s күні сағат %s-ға %s атына %d адамға %d минутқа %s брондағым келеді.", b.Date, b.Time, b.Name, b.People, b.DurationMinutes, map[string]string{"court": "алаңды", "field": "спорт алаңын", "hall": "залды"}[b.Kind])
		}
		return fmt.Sprintf("Пожалуйста, забронируйте %s на %d человек на %s в %s на %d минут на имя %s.", map[string]string{"court": "площадку", "field": "поле", "hall": "зал"}[b.Kind], b.People, b.Date, b.Time, b.DurationMinutes, b.Name)
	}
	if lang == "kk" {
		return fmt.Sprintf("%s күні сағат %s-ға %s атына %d адамға үстел брондағым келеді.", b.Date, b.Time, b.Name, b.People)
	}
	return fmt.Sprintf("Пожалуйста, забронируйте столик на %d человек на %s в %s на имя %s.", b.People, b.Date, b.Time, b.Name)
}

func validName(s string) bool {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 || len(r) > 40 {
		return false
	}
	for _, c := range r {
		if !unicode.IsLetter(c) && c != '-' {
			return false
		}
	}
	return true
}

var risky = regexp.MustCompile(`(?i)(депозит|предоплат|оплат|плат[её]|платить|сумм|тенге|₸|карт|иин|иiн|паспорт|удостовер|адрес|парол|код|номер сч[её]та|взнос|комисси|ақша|төлем|төле|карта|алдын ала|жсн|мекенжай|құпия|номер телефона|телефон нөмір|₽|рубл|доллар|тенге|usd|kzt|сумма|залог|аванс|тысяч|миллион|ақша|төлем|төле|карта|алдын|жарна|кепіл|мың|миллион)`)
var number = regexp.MustCompile(`[0-9]+`)

func hasTimeCue(s string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch word {
		case "время", "времени", "сколько", "завтра", "сегодня", "дата", "дату", "дате", "даты", "сағат", "уақыт", "мерзім", "ертең", "бүгін", "күн", "күні", "неше":
			return true
		}
		if strings.HasPrefix(word, "час") || strings.HasPrefix(word, "сағат") || strings.HasPrefix(word, "уақыт") {
			return true
		}
	}
	return false
}

// Spoken numbers are not interpreted as approved numeric values. A human
// resolves them instead of relying on a language model's extraction.
var spokenNumbers = map[string]bool{
	"ноль": true, "один": true, "одна": true, "одно": true, "одну": true, "два": true, "две": true, "двух": true, "три": true, "трёх": true, "трех": true, "четыре": true, "четырёх": true, "четырех": true, "пять": true, "пяти": true, "шесть": true, "семь": true, "восемь": true, "девять": true, "десять": true, "одиннадцать": true, "двенадцать": true, "тринадцать": true, "четырнадцать": true, "пятнадцать": true, "шестнадцать": true, "семнадцать": true, "восемнадцать": true, "девятнадцать": true, "двадцать": true, "тридцать": true, "сорок": true, "пятьдесят": true, "шестьдесят": true, "сто": true, "тысяча": true, "полтора": true, "половина": true,
	"нөл": true, "бір": true, "екі": true, "үш": true, "төрт": true, "бес": true, "алты": true, "жеті": true, "сегіз": true, "тоғыз": true, "он": true, "жиырма": true, "отыз": true, "қырық": true, "елу": true, "жүз": true, "мың": true,
}

func hasSpokenNumber(s string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if spokenNumbers[word] {
			return true
		}
	}
	return false
}

func validBooking(b Booking) bool {
	if _, err := time.Parse(time.DateOnly, b.Date); err != nil {
		return false
	}
	if _, err := time.Parse("15:04", b.Time); err != nil {
		return false
	}
	if b.Kind == "" {
		if b.DurationMinutes != 0 {
			return false
		}
	} else if (b.Kind != "court" && b.Kind != "field" && b.Kind != "hall") || b.DurationMinutes < 30 || b.DurationMinutes > 480 {
		return false
	}
	return b.People > 0 && b.People <= 100 && validName(b.Name) && (!b.PhoneConsent || b.Phone != "")
}
func allowedNumbers(s string, b Booking) bool {
	allowed := map[string]bool{}
	for _, n := range number.FindAllString(b.Date+" "+b.Time+" "+itoa(b.People)+" "+itoa(b.DurationMinutes), -1) {
		allowed[n] = true
	}
	if b.PhoneConsent {
		for _, n := range number.FindAllString(b.Phone, -1) {
			allowed[n] = true
		}
	}
	for _, n := range number.FindAllString(s, -1) {
		if !allowed[n] {
			return false
		}
	}
	return true
}
func itoa(n int) string { return strconv.Itoa(n) }

// Guard checks an untrusted response and returns only server-owned speech.
// No model-provided free-form speech is returned, even for benign intents.
func Guard(b Booking, heard, raw, lang string) Decision {
	hold := func(reason string) Decision { return Decision{NeedOwner, Hold(lang), reason} }
	if !validBooking(b) || len(raw) > 8192 || len(heard) > 4096 || !uniqueKeys(raw) {
		return hold("invalid")
	}
	if risky.MatchString(heard) || hasSpokenNumber(heard) || hasTimeCue(heard) || !allowedNumbers(heard, b) {
		return hold("unsafe_incoming")
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &envelope) != nil || len(envelope) != 3 || len(envelope["say"]) == 0 || len(envelope["intent"]) == 0 || len(envelope["details"]) == 0 || strings.TrimSpace(string(envelope["details"])) == "null" {
		return hold("invalid")
	}
	var p Proposal
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil {
		return hold("invalid")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return hold("invalid")
	}
	if strings.TrimSpace(p.Say) == "" || len(p.Say) > 1000 || risky.MatchString(p.Say) || !allowedNumbers(p.Say, b) {
		return hold("unsafe_speech")
	}
	switch p.Intent {
	case NeedOwner:
		return hold("owner")
	case End:
		return Decision{End, Goodbye(lang), ""}
	case Continue:
		// Only these exact acknowledgements can be spoken without a decision.
		switch strings.TrimSpace(strings.ToLower(p.Say)) {
		case "спасибо", "хорошо, слушаю", "рақмет", "тыңдап тұрмын":
			if lang == "kk" {
				return Decision{Continue, "Тыңдап тұрмын.", ""}
			}
			return Decision{Continue, "Хорошо, слушаю.", ""}
		default:
			return hold("unrecognized_speech")
		}
	case ConfirmBooking:
		// A positive operator response must itself be unambiguous; never let a
		// model turn an arbitrary or negated transcript into a confirmation.
		heardLower := strings.TrimSpace(strings.ToLower(heard))
		if (b.Kind == "" && (heardLower == "площадка свободна" || heardLower == "поле свободно" || heardLower == "зал свободен")) || (b.Kind != "" && (heardLower == "столик доступен" || heardLower == "да, столик доступен" || heardLower == "үстел бос")) || (heardLower == "площадка свободна" && b.Kind != "court") || (heardLower == "поле свободно" && b.Kind != "field") || (heardLower == "зал свободен" && b.Kind != "hall") {
			return hold("unrecognized_confirmation")
		}
		switch heardLower {
		case "столик доступен", "да, столик доступен", "да, свободно", "всё верно", "все верно", "үстел бос", "бәрі дұрыс", "площадка свободна", "поле свободно", "зал свободен":
		default:
			return hold("unrecognized_confirmation")
		}
		switch strings.TrimSpace(strings.ToLower(p.Say)) {
		case "подтверждаю", "подтверждаю бронь", "бронируйте", "растаймын":
		default:
			return hold("unrecognized_speech")
		}
		d := p.Details
		if d.Kind != b.Kind || d.DurationMinutes != b.DurationMinutes || d.Date != b.Date || d.Time != b.Time || d.People != b.People || d.Name != b.Name || (d.Phone != "" && (!b.PhoneConsent || d.Phone != b.Phone)) {
			return hold("changed_terms")
		}
		// Deliberately use fixed speech rather than the model's say field.
		if lang == "kk" {
			return Decision{ConfirmBooking, "Келісілген шарттар бойынша броньдауды растаймын.", ""}
		}
		return Decision{ConfirmBooking, "Подтверждаю бронь на согласованных условиях.", ""}
	default:
		return hold("unknown_intent")
	}
}
