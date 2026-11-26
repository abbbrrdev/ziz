package helpers

import (
	"strings"

	"github.com/rauan/ziz/internal/i18n"
)

// ConcernSignal and SupportReply implement задача 24, point 6: the meal
// tracker never sets calorie/weight goals and never praises skipping a
// meal; if the person's own words suggest disordered eating, compensatory
// behaviour or hating their body, Ziz responds softly, with no numbers, and
// offers support instead of logging a normal entry. Deterministic keyword
// matching (ru/kk), not the model — same reasoning as internal/elder's
// antifraud detector: the safe response must fire the same way every time.
func ConcernSignal(text string) bool {
	norm := normalizeForMatch(text)
	for _, p := range concernPhrases {
		if strings.Contains(norm, p) {
			return true
		}
	}
	return false
}

var concernPhrases = []string{
	// starvation / restriction
	"не ем уже", "ничего не ем", "не буду есть", "голодаю", "голодание", "сутки не ела", "сутки не ел",
	"день не ела", "день не ел", "морю себя голодом", "ем одно яблоко в день",
	// compensatory behaviour
	"вызвала рвоту", "вызвал рвоту", "вырвало специально", "очищение после еды", "слабительные чтобы похудеть",
	"сожгу калории за переедание", "накажу себя за еду",
	// body hate / self-criticism tied to eating
	"ненавижу своё тело", "ненавижу свое тело", "отвратительная туша", "я жирная корова", "я жирный боров",
	"не заслуживаю еды", "не имею права есть",
	// kk
	"аштықпын", "тамақ ішпей жүрмін", "өз денемді жек көремін", "тамақ ішуге хақым жоқ",
}

// SupportReply never mentions numbers (calories, weight, days) — exactly
// the softness the tracker must keep even when it declines to log.
func SupportReply(language string) string {
	switch i18n.Render(language) {
	case "kk":
		return "Бұл маңызды нәрсе сияқты — сандарды санаудың қажеті жоқ. Егер қиын болса, жақыныңызбен немесе маманмен " +
			"сөйлескен жөн болар. Мен жаныңызда, қаласаңыз қарапайым сөзбен айта аласыз."
	case "en":
		return "This sounds important — let's skip the numbers and counting. If it's hard, it might help to talk to someone " +
			"close to you or a specialist. I'm here — you can just say how you're doing, in your own words."
	default:
		return "Это звучит важно — давай без цифр и подсчётов. Если тяжело, возможно, стоит поговорить с близким человеком " +
			"или специалистом. Я рядом — можешь просто сказать, как дела, своими словами."
	}
}

func normalizeForMatch(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	return s
}
