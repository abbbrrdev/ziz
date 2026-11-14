package elder

import "strings"

// ScamSignal and AlarmSignal scan what an elder said — by phone or by text,
// it does not matter which — for classic scam scripts and safety
// emergencies, in Russian and Kazakh. Deterministic keyword matching, not
// the model: the warning and the family alert must fire the same way every
// time regardless of how the realtime voice model feels like responding.
// See docs/tasks/19-elder-mode.md, point 3 and 5.

// ScamCategory names one kind of fraud script. The zero value means "no
// signal detected".
type ScamCategory string

const (
	ScamBankSecurity  ScamCategory = "bank_security"  // caller claims to be the bank's security team
	ScamSMSCode       ScamCategory = "sms_code"       // asked to read out an SMS/confirmation code
	ScamCardData      ScamCategory = "card_data"      // asked for CVV, PIN or the full card number
	ScamMoneyTransfer ScamCategory = "money_transfer" // asked to transfer money to a card or number
	ScamPaymentLink   ScamCategory = "payment_link"   // asked to "pay" via a link
)

// Label is the short, content-free description used in a helper
// notification — never the elder's own words, see docs/tasks/19-elder-mode.md
// ("только факт и время, без содержания переписки").
func (c ScamCategory) Label() string {
	switch c {
	case ScamBankSecurity:
		return "звонили, представившись службой безопасности банка"
	case ScamSMSCode:
		return "просили назвать код из СМС"
	case ScamCardData:
		return "просили данные банковской карты"
	case ScamMoneyTransfer:
		return "просили перевести деньги"
	case ScamPaymentLink:
		return "просили оплатить по ссылке"
	default:
		return "подозрительная просьба"
	}
}

// scamOrder fixes the category returned when more than one list of phrases
// matches the same message, so ScamSignal is deterministic.
var scamOrder = []ScamCategory{ScamBankSecurity, ScamSMSCode, ScamCardData, ScamMoneyTransfer, ScamPaymentLink}

var scamPhrases = map[ScamCategory][]string{
	ScamBankSecurity: {
		"служба безопасности банка", "служба безопасности", "сотрудник банка",
		"звонок из банка", "мы из банка", "это банк, звонит", "звонит ваш банк",
		"банктің қауіпсіздік қызметі", "банк қызметкерімін", "банктен хабарласып тұрмын",
	},
	ScamSMSCode: {
		"код из смс", "код из сообщения", "смс-код", "смс код назовите", "смс код скажите",
		"код подтверждения назовите", "назовите код", "скажите код", "продиктуйте код",
		"пришёл код назовите", "пришел код назовите", "озвучьте код", "код пришёл сейчас назовите",
		"смс кодын айт", "кодты айт", "құпия кодты айт",
	},
	ScamCardData: {
		"cvv", "cvc", "три цифры с обратной стороны", "срок действия карты назовите",
		"пин-код карты", "пин код карты", "номер карты назовите", "данные карты назовите",
		"продиктуйте номер карты", "картаның нөмірін айт", "картаның құпия кодын айт", "құпия кодын айт",
	},
	ScamMoneyTransfer: {
		"переведите деньги", "переведите на карту", "переведи деньги", "переведи на карту",
		"скинь деньги на карту", "срочно переведите", "срочно переведи", "пришлите деньги на карту",
		"отправьте деньги на карту", "перечислите деньги", "ақша аударыңыз", "ақша аудар",
		"картаға ақша аудар",
	},
	ScamPaymentLink: {
		"оплатите по ссылке", "перейдите по ссылке и оплатите", "ссылка на оплату",
		"оплатить по ссылке, чтобы отменить", "откройте ссылку и оплатите",
		"сілтеме арқылы төле", "сілтеме бойынша төлеуіз",
	},
}

// ScamSignal reports whether text contains a known fraud-script phrase and,
// if so, which category it belongs to.
func ScamSignal(text string) (ScamCategory, bool) {
	norm := normalizeForMatch(text)
	for _, cat := range scamOrder {
		for _, phrase := range scamPhrases[cat] {
			if strings.Contains(norm, phrase) {
				return cat, true
			}
		}
	}
	return "", false
}

var alarmPhrases = []string{
	"мне плохо", "мне стало плохо", "мне очень плохо", "я упала", "я упал",
	"помогите", "помоги мне срочно", "помогите мне", "вызовите скорую", "вызови скорую",
	"нужна скорая", "болит сердце", "не могу встать", "не могу подняться",
	"упала и не могу подняться", "упал и не могу подняться", "задыхаюсь", "кровь идёт",
	"жаман болып тұрмын", "құлап қалдым", "көмектесіңдер", "жедел жәрдем керек",
	"тұра алмай жатырмын", "жүрегім ауырады",
}

// AlarmSignal reports whether text contains a safety-emergency phrase —
// Ziz tells the elder to call 103/112 and notifies helpers immediately
// (unlike ScamSignal, the full situation is passed on, not just the fact).
func AlarmSignal(text string) bool {
	norm := normalizeForMatch(text)
	for _, p := range alarmPhrases {
		if strings.Contains(norm, p) {
			return true
		}
	}
	return false
}

func normalizeForMatch(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	return s
}
