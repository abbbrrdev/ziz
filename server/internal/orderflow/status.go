package orderflow

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ruMonths = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

// Details is one human line with everything known about the order:
// «торт «Трилече», на 10 человек, самовывоз 5 декабря в 18:00, на имя Рауан».
func (o Order) Details() string {
	var parts []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	add(o.Item)
	add(o.Quantity)
	when := humanDate(o.Date)
	if t := strings.TrimSpace(o.Time); t != "" {
		when = strings.TrimSpace(when + " в " + t)
	}
	add(strings.TrimSpace(strings.TrimSpace(o.Fulfillment) + " " + when))
	if n := strings.TrimSpace(o.Name); n != "" {
		add("на имя " + n)
	}
	add(o.Notes)
	return strings.Join(parts, ", ")
}

// Message is the first message to the venue — everything it needs to take
// the order without asking back.
func (o Order) Message() string {
	where := ""
	if o.Branch != nil && o.Branch.Label() != "" {
		where = " (точка " + o.Branch.Label() + ")"
	}
	return "Здравствуйте! Хочу сделать заказ" + where + ": " + o.Details() + ". Подскажите, пожалуйста, можно оформить?"
}

// ConfirmedLine is the chat's final line: «✅ Тәп-Тәтті подтвердили:
// Трилече, самовывоз 5.12 в 18:00, Сарайшык 5».
func (o Order) ConfirmedLine() string {
	parts := []string{strings.TrimSpace(o.Item)}
	when := shortDate(o.Date)
	if o.Time != "" {
		when = strings.TrimSpace(when + " в " + o.Time)
	}
	if f := strings.TrimSpace(strings.TrimSpace(o.Fulfillment) + " " + when); f != "" {
		parts = append(parts, f)
	}
	if o.Branch != nil && o.Branch.Label() != "" {
		parts = append(parts, o.Branch.Label())
	}
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return "✅ " + o.Business + " подтвердили: " + strings.Join(kept, ", ")
}

func humanDate(s string) string {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return strings.TrimSpace(s)
	}
	return fmt.Sprintf("%d %s", d.Day(), ruMonths[d.Month()-1])
}

func shortDate(s string) string {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return strings.TrimSpace(s)
	}
	return fmt.Sprintf("%d.%02d", d.Day(), int(d.Month()))
}

// StatusText answers «что там с тортом?» from the order's state alone.
func StatusText(o Order, loc *time.Location) string {
	who := o.Business
	switch o.Status {
	case ChoosingBranch:
		return fmt.Sprintf("Ждём, с какой точки %s забираете — список выше, ответьте цифрой.", who)
	case NeedTime:
		return "Нужно другое время: в " + o.Time + " точка закрыта. Во сколько удобно?"
	case AwaitingConfirm:
		return "Сообщение для " + who + " готово — жду вашего «Да» на карточке."
	case Sent, Silent:
		since := o.FirstSentAt
		if since.IsZero() {
			since = o.Created
		}
		s := fmt.Sprintf("Ждём ответа %s с %s, написали %s.", who, since.In(loc).Format("15:04"), timesWord(o.ZizCount))
		if o.Status == Silent {
			s += " Могу позвонить или написать в другую точку."
		}
		return s
	case Question:
		return fmt.Sprintf("%s спросили: «%s» — что ответить?", who, o.Question)
	case Prepayment:
		amount := ""
		if o.Amount != "" {
			amount = " " + o.Amount
		}
		return fmt.Sprintf("%s просят предоплату%s. Оплачиваете вы сами, я не плачу; после оплаты напишите «оплатил» — передам им.", who, amount)
	case Confirmed:
		return o.ConfirmedLine()
	case Declined:
		return fmt.Sprintf("%s отказали: «%s». Написать в другую точку?", who, o.LastBusiness)
	}
	return "Заказ отменён."
}

func timesWord(n int) string {
	if n <= 0 {
		n = 1
	}
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("%d раз", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("%d раза", n)
	}
	return fmt.Sprintf("%d раз", n)
}

var (
	statusAsks  = []string{"что там", "как там", "что с ", "есть новости", "какие новости", "ну что", "статус", "ответили", "подтвердили", "что по ", "қалай", "не слышно"}
	orderNouns  = []string{"заказ", "торт", "бронь", "кондитер", "доставк", "самовывоз", "тапсырыс"}
	wordSplitRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// IsStatusQuery reports whether text asks about this order: a status
// phrase plus a word of the order (item, chain, «заказ»), or a status
// phrase addressed to Ziz.
func IsStatusQuery(text string, o Order, addressed bool) bool {
	t := strings.ToLower(text)
	if !hasAny(t, statusAsks) {
		return false
	}
	if addressed && len([]rune(t)) <= 60 {
		return true
	}
	if hasAny(t, orderNouns) {
		return true
	}
	words := wordSplitRe.Split(strings.ToLower(o.Item+" "+o.Business), -1)
	for _, w := range words {
		if len([]rune(w)) >= 4 && strings.Contains(t, stem(w)) {
			return true
		}
	}
	return SameChain(t, append([]string{o.Business}, o.Aliases...)...)
}

// stem cuts a Russian ending so «торт»/«тортом», «трилече»/«трилече» meet.
func stem(w string) string {
	r := []rune(w)
	if len(r) > 5 {
		return string(r[:len(r)-2])
	}
	return w
}

// ---- working hours and silence ----

var hoursRange = regexp.MustCompile(`(\d{1,2})[:.](\d{2})\s*[–\-—]\s*(\d{1,2})[:.](\d{2})`)

// OpenAt reports whether a branch with these hours works at t. Unknown or
// unreadable hours count as 09:00–21:00.
func OpenAt(hours string, t time.Time) bool {
	h := strings.ToLower(strings.TrimSpace(hours))
	min := t.Hour()*60 + t.Minute()
	switch {
	case strings.Contains(h, "круглосуточно") || strings.Contains(h, "24/7"):
		return true
	case strings.Contains(h, "выходной") || strings.Contains(h, "закрыт"):
		return false
	}
	ranges := hoursRange.FindAllStringSubmatch(h, -1)
	if len(ranges) == 0 {
		return min >= 9*60 && min < 21*60
	}
	for _, m := range ranges {
		from := atoi(m[1])*60 + atoi(m[2])
		to := atoi(m[3])*60 + atoi(m[4])
		if to <= from {
			to += 24 * 60
		}
		if (min >= from && min < to) || (min+24*60 >= from && min+24*60 < to) {
			return true
		}
	}
	return false
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

const (
	RemindAfter   = 30 * time.Minute // venue silent this long in working hours → one reminder to the venue
	EscalateAfter = 60 * time.Minute // then silent this long → tell the chat, offer a call or another branch
)

// SilenceStep is what the watcher should do about a silent venue.
type SilenceStep int

const (
	SilenceNone SilenceStep = iota
	SilenceRemind
	SilenceEscalate
)

// Silence decides the next step for an order waiting for its venue. Time
// only counts while the branch is open (checked at now).
func Silence(o Order, now time.Time) SilenceStep {
	if o.Status != Sent || o.LastZizAt.IsZero() {
		return SilenceNone
	}
	hours := ""
	if o.Branch != nil {
		hours = o.Branch.Hours
	}
	if !OpenAt(hours, now) {
		return SilenceNone
	}
	quiet := now.Sub(o.LastZizAt)
	switch {
	case !o.Reminded && quiet >= RemindAfter:
		return SilenceRemind
	case o.Reminded && quiet >= EscalateAfter:
		return SilenceEscalate
	}
	return SilenceNone
}

// ReminderText is the one polite nudge to a silent venue.
func (o Order) ReminderText() string {
	return "Здравствуйте! Напомню про заказ: " + o.Details() + ". Подскажите, пожалуйста, получится?"
}

// SilentText is the chat message after the reminder went unanswered too.
func (o Order) SilentText(loc *time.Location) string {
	since := o.FirstSentAt
	if since.IsZero() {
		since = o.Created
	}
	return fmt.Sprintf("%s молчат с %s (написали %s). Позвонить им или написать в другую точку?", o.Business, since.In(loc).Format("15:04"), timesWord(o.ZizCount))
}
