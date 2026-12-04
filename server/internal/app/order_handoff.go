package app

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/rich"
)

// orderLink is an order web_task was placing; kept in memory only, until
// the browser finishes (or the person picks how to continue).
type orderLink struct {
	owner string         // personal handle of the person who asked
	group *group.Message // the group the request came from, nil for a private chat
	site  string
	order agent.WebOrder
}

// orderHandoffs implements agent.OrderLinker: when a site needs a login,
// password, CAPTCHA or payment, the person gets «✉️ Написать / 📞 Позвонить /
// 🔗 Оформить самому / Отмена» with every collected detail, privately.
type orderHandoffs struct {
	mu       sync.Mutex
	sessions map[string]orderLink // browser session id → order
	choices  map[string]orderLink // action batch id → order
}

func newOrderHandoffs() *orderHandoffs {
	return &orderHandoffs{sessions: map[string]orderLink{}, choices: map[string]orderLink{}}
}

func (h *orderHandoffs) LinkBrowserOrder(owner string, grp *group.Message, sessionID, site string, order agent.WebOrder) {
	var g *group.Message
	if grp != nil {
		c := *grp
		c.Image, c.ImageMIME = nil, ""
		g = &c
	}
	h.mu.Lock()
	h.sessions[sessionID] = orderLink{owner: owner, group: g, site: site, order: order}
	h.mu.Unlock()
}

func (h *orderHandoffs) take(sessionID string) (orderLink, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, ok := h.sessions[sessionID]
	delete(h.sessions, sessionID)
	return l, ok
}

// orderHandoffText is the private message: self-contained (which group,
// what, every detail) so it reads fine without the group chat in front.
func orderHandoffText(l orderLink) string {
	business := strings.TrimSpace(l.order.Business)
	if business == "" {
		business = siteHost(l.site)
	}
	var b strings.Builder
	details := l.order.Details()
	if l.group != nil {
		b.WriteString("Заказ из группы")
		if t := strings.TrimSpace(l.group.GroupTitle); t != "" {
			b.WriteString(" «" + t + "»")
		}
		b.WriteString(": " + details + ".\n")
		b.WriteString("На сайте " + business + " нужен вход в аккаунт. Как продолжим?")
	} else {
		b.WriteString("Для заказа на сайте нужен вход в аккаунт. Могу заказать напрямую у " + business + ".")
		if details != "" {
			b.WriteString("\nЗаказ: " + details + ".")
		}
	}
	b.WriteString("\n✉️ Написать им в WhatsApp / 📞 Позвонить")
	if l.site != "" {
		b.WriteString(" / 🔗 Оформить самому: " + l.site)
	}
	return b.String()
}

func siteHost(site string) string {
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		return strings.TrimPrefix(u.Host, "www.")
	}
	return "сайте"
}

func orderHandoffOptions() rich.Options {
	return rich.Options{Title: "Как продолжим заказ?", Items: []rich.Option{
		{Title: "✉️ Написать", Choice: "order_handoff:write"},
		{Title: "📞 Позвонить", Choice: "order_handoff:call"},
		{Title: "🔗 Оформить самому", Choice: "order_handoff:self"},
		{Title: "Отмена", Choice: "order_handoff:cancel"},
	}}
}

// offerOrderHandoff replaces the technical «нужны вход, пароль, CAPTCHA…»
// stop with a direct-contact offer. Returns false when nothing could be
// shown, so the caller falls back to the plain outcome.
func (a *app) offerOrderHandoff(ctx context.Context, r router, l orderLink) bool {
	if a.confirm == nil || a.confirm.rich == nil || a.orders == nil {
		return false
	}
	if err := r.Send(ctx, l.owner, orderHandoffText(l)); err != nil {
		a.log.Warn("order handoff: send", "err", err)
		return false
	}
	batch, err := a.confirm.rich.showOptions(ctx, l.owner, nil, orderHandoffOptions(), "button_order_handoff")
	if err != nil || batch.ID == "" {
		a.log.Warn("order handoff: card", "err", err)
		return true // the text with the site link is already there
	}
	a.orders.mu.Lock()
	a.orders.choices[batch.ID] = l
	a.orders.mu.Unlock()
	if l.group != nil {
		if err := r.Send(ctx, l.group.GroupID, i18n.T(a.userLang(l.group.GroupID), "order.handoff_group_note", group.DisplayName(l.group.Author))); err != nil {
			a.log.Warn("order handoff: group note", "err", err)
		}
	}
	return true
}

// orderHandoffAction resolves a tap on the handoff card. «Написать» and
// «Позвонить» go through the usual pending confirmation card of
// contact_business / call_business with the collected details.
func (a *app) orderHandoffAction(ctx context.Context, act action.Action) (string, bool) {
	mode, ok := strings.CutPrefix(act.Payload, "order_handoff:")
	if !ok || a.orders == nil {
		return "", false
	}
	a.orders.mu.Lock()
	l, found := a.orders.choices[act.BatchID]
	if found && act.Owner == l.owner {
		delete(a.orders.choices, act.BatchID)
	}
	a.orders.mu.Unlock()
	if !found || act.Owner != l.owner {
		return "[internal note — do not quote, reply in the user's language] this order card has expired; ask the person what to do", true
	}
	details := l.order.Details()
	switch mode {
	case "cancel":
		return "[Заказ отменён по просьбе человека: " + details + "]", true
	case "self":
		return "[internal note — do not quote, reply in the user's language] the person will order on the site themselves: " + l.site + ". Reply in one short line with the details to enter: " + details, true
	case "write", "call":
	default:
		return "", false
	}
	if strings.TrimSpace(l.order.Phone) == "" {
		return "[internal note — do not quote, reply in the user's language] the person chose to " + map[string]string{"write": "write to", "call": "call"}[mode] +
			" «" + l.order.Business + "» about the order: " + details + ". The venue's number is unknown: find it with find_places, then call " +
			map[string]string{"write": "contact_business", "call": "call_business"}[mode] + " with these details", true
	}
	kind, args := "contact_business", map[string]any{"business": l.order.Business, "phone": l.order.Phone, "purpose": "заказ: " + details, "message": l.order.Message()}
	if mode == "call" {
		kind = "call_business"
		args = map[string]any{"business": l.order.Business, "phone": l.order.Phone, "purpose": l.order.CallPurpose(), "on_behalf_of": l.order.Name}
	}
	raw, _ := json.Marshal(args)
	summary, err := a.agent.ConfirmSummary(ctx, kind, l.owner, raw)
	if err == nil {
		err = a.confirm.Propose(ctx, l.owner, nil, kind, summary, "", raw)
	}
	if err != nil {
		a.log.Warn("order handoff: propose", "kind", kind, "err", err)
		return "[internal note — do not quote, reply in the user's language] couldn't prepare the " + kind + " card (" + err.Error() + "); order details: " + details, true
	}
	return "[internal note — do not quote, reply in the user's language] a confirmation card with the order details was shown; wait for the person's explicit yes, don't repeat it", true
}

// orderOutcome is the hook in sendBrowserbaseOutcome: a blocked site with a
// linked order becomes the branch choice of the order flow (or, without it,
// the handoff offer); any other outcome just drops the link.
func (a *app) orderOutcome(ctx context.Context, r router, o browserbase.Outcome) bool {
	if a.orders == nil || o.AwaitingConfirm {
		return false // a paused session resumes under the same id
	}
	l, ok := a.orders.take(o.ID)
	if !ok || !o.Blocked {
		return false
	}
	if l.site == "" {
		l.site = o.HandoffURL
	}
	if a.orderFlow != nil && a.orderFlow.fromBlockedSite(ctx, l) {
		return true // Ziz finishes the order itself through the venue's WhatsApp
	}
	return a.offerOrderHandoff(ctx, r, l)
}
