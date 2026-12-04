package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/group"
)

// WebOrder is the structured order web_task is placing on a site. It lets
// the server offer «написать / позвонить заведению» with every detail
// already filled in when the site turns out to need a login or payment,
// and check the venue's hours before anything is shown.
type WebOrder struct {
	Business    string `json:"business"`              // «Тәп-Тәтті»
	Phone       string `json:"phone,omitempty"`       // WhatsApp or phone of the venue, +7…
	Item        string `json:"item,omitempty"`        // «торт «Трилече»»
	Quantity    string `json:"quantity,omitempty"`    // «на 10 человек», «2 шт»
	Date        string `json:"date,omitempty"`        // YYYY-MM-DD
	Time        string `json:"time,omitempty"`        // HH:MM
	Fulfillment string `json:"fulfillment,omitempty"` // самовывоз | доставка
	Name        string `json:"name,omitempty"`        // на чьё имя
	Hours       string `json:"hours,omitempty"`       // часы работы из find_places, как есть
}

// orderSchema is the optional "order" property of web_task.
const orderSchema = `"order":{"type":"object","description":"если это заказ/бронь в конкретном заведении — его детали; сервер проверит часы работы, а при входе/CAPTCHA/оплате на сайте сам найдёт точки сети и доведёт заказ через WhatsApp заведения в этом же чате","properties":{
	"business":{"type":"string"},"phone":{"type":"string","description":"WhatsApp или телефон заведения из find_places"},
	"item":{"type":"string"},"quantity":{"type":"string"},"date":{"type":"string","description":"YYYY-MM-DD"},"time":{"type":"string","description":"HH:MM"},
	"fulfillment":{"type":"string","description":"самовывоз или доставка"},"name":{"type":"string","description":"на чьё имя"},
	"hours":{"type":"string","description":"поле hours места из find_places, как есть; пусто — если не знаешь"}}}`

// OrderLinker remembers which browser session places which order, so a
// blocked site can be turned into a direct contact (internal/app).
type OrderLinker interface {
	LinkBrowserOrder(owner string, grp *group.Message, sessionID, site string, order WebOrder)
}

func (a *Agent) SetOrderLinker(l OrderLinker) { a.orderLinker = l }

func (o WebOrder) empty() bool {
	return strings.TrimSpace(o.Business) == "" && strings.TrimSpace(o.Item) == ""
}

// Details is one human line with everything collected so far:
// «торт «Трилече», на 10 человек, самовывоз 5 декабря в 15:00, на имя Рауан».
func (o WebOrder) Details() string {
	var parts []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	add(o.Item)
	add(o.Quantity)
	when := strings.TrimSpace(humanDate(o.Date))
	if t := strings.TrimSpace(o.Time); t != "" {
		when = strings.TrimSpace(when + " в " + t)
	}
	add(strings.TrimSpace(strings.TrimSpace(o.Fulfillment) + " " + when))
	if n := strings.TrimSpace(o.Name); n != "" {
		add("на имя " + n)
	}
	return strings.Join(parts, ", ")
}

// CallPurpose is Details without the name — call_business carries the name
// separately and its card has a tight length limit.
func (o WebOrder) CallPurpose() string {
	o.Name = ""
	return o.Details()
}

// Message is a polite first message to the venue with the order details.
func (o WebOrder) Message() string {
	return "Здравствуйте! Хочу сделать заказ: " + o.Details() + ". Подскажите, пожалуйста, можно оформить?"
}

var ruMonths = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

func humanDate(s string) string {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return fmt.Sprintf("%d %s", d.Day(), ruMonths[d.Month()-1])
}

// parseWebOrder reads web_task's optional order; nil when absent or empty.
func parseWebOrder(raw json.RawMessage) *WebOrder {
	if len(raw) == 0 {
		return nil
	}
	var o WebOrder
	if json.Unmarshal(raw, &o) != nil || o.empty() {
		return nil
	}
	return &o
}

// orderHoursResult is web_task's answer when the order time is outside the
// venue's hours: nothing is started and the person is asked for another time.
func orderHoursResult(o *WebOrder) (map[string]any, string) {
	if o == nil {
		return nil, ""
	}
	closed, unknown := checkOrderHours(o.Hours, o.Time)
	if closed != "" {
		return map[string]any{"started": false, "closed": true,
			"note": "[internal note — reply in the user's language] the venue is closed at that time; nothing was started. Tell the person exactly: «" + closed + "»"}, ""
	}
	if unknown {
		return nil, hoursUnknownNote
	}
	return nil, ""
}

// ConfirmSummary is the confirmation card text a pending-gated tool would
// show for args — used by internal/app when it proposes such a tool itself
// (e.g. «✉️ Написать» after a site needed a login).
func (a *Agent) ConfirmSummary(ctx context.Context, kind, owner string, args json.RawMessage) (string, error) {
	t, ok := a.toolIndex[kind]
	if !ok || t.confirmSummary == nil {
		return "", errors.New("not a confirmable tool: " + kind)
	}
	return t.confirmSummary(ctx, a, toolCtx{handle: owner, now: time.Now().In(a.loc)}, args)
}
