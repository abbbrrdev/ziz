package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/store"
)

// orderFlowManager implements agent.OrderFlow: an order Ziz finishes by
// itself when a site can't take it. Everything goes back to the chat the
// order came from; only personal data (a phone the venue asks for) is asked
// in the author's DM, with a word in the group about it. Ziz never pays.
type orderFlowManager struct {
	a     *app
	r     router
	store *orderflow.Store
	mu    sync.Mutex // one venue/author event at a time per process
}

// startOrderFlow opens data/orders.json and wires the flow into the agent;
// it needs the venue chat (outreach), the confirmation cards and the key.
func (a *app) startOrderFlow(ctx context.Context, r router, wg *sync.WaitGroup) {
	if a.outreach == nil || a.confirm == nil || len(a.cfg.SecretKey) == 0 {
		return
	}
	st, err := orderflow.Open(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		a.log.Warn("order flow disabled", "err", err)
		return
	}
	a.orderFlow = &orderFlowManager{a: a, r: r, store: st}
	a.agent.SetOrderFlow(a.orderFlow)
	wg.Add(1)
	go func() { defer wg.Done(); a.orderFlow.watch(ctx) }()
}

// groupMessage rebuilds the group context a card needs (author-only taps).
func (o orderFlowCtx) groupMessage() *group.Message {
	if !o.InGroup() {
		return nil
	}
	return &group.Message{Channel: o.Channel, GroupID: o.Chat, GroupTitle: o.GroupTitle, Author: group.Author{ID: o.Author, Name: o.AuthorName}}
}

type orderFlowCtx struct{ orderflow.Order }

// say posts text to the order's chat and keeps it in that chat's history,
// so the model knows what Ziz already said when the chat continues.
func (f *orderFlowManager) say(ctx context.Context, chat, text string) {
	if err := f.r.Send(ctx, chat, text); err != nil {
		f.a.log.Warn("order flow: send", "chat", chat, "err", err)
		return
	}
	if err := f.a.store.AppendHistory(chat, store.Turn{Role: "assistant", Text: text, At: f.a.now()}); err != nil {
		f.a.log.Warn("order flow: history", "chat", chat, "err", err)
	}
}

// address is «Рауан, » in a group, "" in a private chat.
// addressed lower-cases text's first letter after «Рауан, ».
func addressed(o orderflow.Order, text string) string {
	a := address(o)
	r := []rune(text)
	if a == "" || len(r) == 0 {
		return text
	}
	r[0] = []rune(strings.ToLower(string(r[0])))[0]
	return a + string(r)
}

func address(o orderflow.Order) string {
	if o.InGroup() && strings.TrimSpace(o.AuthorName) != "" {
		return o.AuthorName + ", "
	}
	return ""
}

func (f *orderFlowManager) BeginOrder(ctx context.Context, grp *group.Message, o orderflow.Order) error {
	o, err := f.store.Create(o)
	if err != nil {
		return err
	}
	return f.showBranches(ctx, o, grp)
}

func (f *orderFlowManager) showBranches(ctx context.Context, o orderflow.Order, grp *group.Message) error {
	if grp == nil {
		grp = orderFlowCtx{o}.groupMessage()
	}
	if len(o.Branches) == 1 {
		f.say(ctx, o.Chat, orderflow.BranchesText(o.Business, o.City, o.Branches))
		return f.pickBranch(ctx, o, 0)
	}
	items := make([]rich.Option, len(o.Branches))
	for i, b := range o.Branches {
		sub := b.Hours
		if b.Phone != "" {
			sub = strings.Trim(sub+" · "+b.Phone, " ·")
		}
		items[i] = rich.Option{Title: trimRunes(b.Label(), 110), Subtitle: trimRunes(sub, 300), Choice: fmt.Sprintf("order_branch:%s:%d", o.ID, i)}
	}
	header := orderflow.BranchesText(o.Business, o.City, o.Branches)
	title, _, _ := strings.Cut(header, ":")
	title = trimRunes(title+" — с какой забираете?", 160)
	if _, err := f.a.confirm.rich.showOptions(ctx, o.Chat, grp, rich.Options{Title: title, Items: items}, "order_branch"); err != nil && err != rich.ErrAlreadyShown {
		f.say(ctx, o.Chat, header) // no card on this channel — the numbered text still works with «ответьте цифрой»
		return nil
	}
	_ = f.a.store.AppendHistory(o.Chat, store.Turn{Role: "assistant", Text: header, At: f.a.now()})
	return nil
}

func (f *orderFlowManager) OrderStatus(chat string) string {
	var lines []string
	for _, o := range f.store.Active(chat) {
		lines = append(lines, orderflow.StatusText(o, f.a.cfg.Location))
	}
	return strings.Join(lines, "\n")
}

// confirmedSend runs after the author's «Да» on an order_send card: the
// exact message from the card goes to the branch's WhatsApp.
func (f *orderFlowManager) confirmedSend(ctx context.Context, owner string, raw json.RawMessage) string {
	var p struct {
		OrderID string `json:"order_id"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &p)
	o, ok := f.store.Get(p.OrderID)
	if !ok || o.Chat != owner || o.Status != orderflow.AwaitingConfirm || o.Branch == nil || p.Message == "" {
		return "[internal note — do not quote, reply in the user's language] this order card is no longer current; nothing was sent"
	}
	t, err := f.a.outreach.Start(ctx, o.Chat, o.Business+", "+o.Branch.Label(), o.Branch.Phone, "заказ: "+o.Details(), p.Message)
	if err != nil {
		return "[internal note — do not quote, reply in the user's language] the message to " + o.Business + " was not sent: " + err.Error()
	}
	f.orderSent(o.ID, t.ID)
	return "[internal note — do not quote, reply in the user's language] the order message went to " + o.Business + " (" + o.Branch.Label() +
		") in WhatsApp. Tell the chat in one short line that you wrote and will report their answer here."
}

// cancelSend is «Нет» on an order_send card.
func (f *orderFlowManager) cancelSend(raw json.RawMessage) {
	var p struct {
		OrderID string `json:"order_id"`
	}
	_ = json.Unmarshal(raw, &p)
	_, _ = f.store.Update(p.OrderID, func(o *orderflow.Order) error { o.Status = orderflow.Cancelled; return nil })
}

func (f *orderFlowManager) orderSent(orderID, threadID string) {
	now := f.a.now()
	if _, err := f.store.Update(orderID, func(o *orderflow.Order) error {
		o.ThreadID, o.Status, o.Via = threadID, orderflow.Sent, orderflow.ChannelWhatsApp
		if o.FirstSentAt.IsZero() {
			o.FirstSentAt = now
		}
		o.LastZizAt, o.ZizCount, o.Reminded = now, o.ZizCount+1, false
		return nil
	}); err != nil {
		f.a.log.Warn("order flow: link thread", "order", orderID, "err", err)
	}
}

// orderAction resolves taps on the flow's own cards: a branch, or what to
// do about a silent venue. handled=false for any other card.
func (f *orderFlowManager) orderAction(ctx context.Context, act action.Action) (string, bool) {
	kind, rest, ok := strings.Cut(act.Payload, ":")
	if !ok || (kind != "order_branch" && kind != "order_silent") {
		return "", false
	}
	id, arg, _ := strings.Cut(rest, ":")
	o, found := f.store.Get(id)
	if !found || o.Chat != act.Owner || !o.Open() {
		return "[internal note — do not quote, reply in the user's language] this order card has expired; ask what to do", true
	}
	if o.InGroup() && act.Author != "" && act.Author != o.Author {
		return "[internal note — do not quote, reply in the user's language] only the person who asked for the order can choose", true
	}
	done := "[internal note — do not quote, reply in the user's language] the next step of the order is already in the chat; reply with nothing or one very short line"
	if kind == "order_branch" {
		i, err := strconv.Atoi(arg)
		if err != nil || i < 0 || i >= len(o.Branches) {
			return "[internal note — do not quote, reply in the user's language] unknown branch; ask again", true
		}
		if err := f.pickBranch(ctx, o, i); err != nil {
			return "[internal note — do not quote, reply in the user's language] couldn't prepare the order card: " + err.Error(), true
		}
		return done, true
	}
	switch arg {
	case "call":
		if err := f.propose(ctx, o, orderflow.ChannelCall); err != nil {
			return "[internal note — do not quote, reply in the user's language] couldn't prepare the call: " + err.Error(), true
		}
	case "branch":
		if err := f.otherBranch(ctx, o); err != nil {
			return "[internal note — do not quote, reply in the user's language] " + err.Error(), true
		}
	default: // wait
		_, _ = f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status, o.LastZizAt = orderflow.Sent, f.a.now(); return nil })
		f.say(ctx, o.Chat, "Хорошо, ждём ещё. Напишу, как ответят.")
	}
	return done, true
}

// pickBranch stores the chosen branch, checks its hours at the pickup time
// and shows the send card — or asks for another time.
func (f *orderFlowManager) pickBranch(ctx context.Context, o orderflow.Order, i int) error {
	b := o.Branches[i]
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.Branch = &b; return nil })
	if err != nil {
		return err
	}
	if b.Phone == "" {
		_, _ = f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status = orderflow.ChoosingBranch; return nil })
		f.say(ctx, o.Chat, "У точки "+b.Label()+" нет телефона в справочнике. Выберите другую или пришлите их номер.")
		return nil
	}
	if closed, _ := agent.OrderHoursCheck(b.Hours, o.Time); closed != "" {
		_, _ = f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status = orderflow.NeedTime; return nil })
		f.say(ctx, o.Chat, addressed(o, closed))
		return nil
	}
	return f.propose(ctx, o, orderflow.ChannelWhatsApp)
}

// propose shows the one card: branch, channel and the full message, then
// the author-only «Да/Нет». Nothing reaches the venue before «Да».
func (f *orderFlowManager) propose(ctx context.Context, o orderflow.Order, via string) error {
	if o.Branch == nil || o.Branch.Phone == "" {
		return fmt.Errorf("no branch phone")
	}
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status, o.Via = orderflow.AwaitingConfirm, via; return nil })
	if err != nil {
		return err
	}
	return f.showSendCard(ctx, o, via)
}

func (f *orderFlowManager) showSendCard(ctx context.Context, o orderflow.Order, via string) (err error) {
	b := *o.Branch
	business := o.Business + ", " + b.Label()
	var head strings.Builder
	head.WriteString("📍 " + business)
	if b.Hours != "" {
		head.WriteString(" (" + b.Hours + ")")
	}
	// order_send is a server-only pending kind (no tool proposes it): the
	// message is built here from the order, shown in full above the card,
	// and exactly that text is sent after «Да» (confirmedSend).
	kind, summary := "order_send", trimRunes("✉️ Отправить это сообщение в WhatsApp «"+business+"»?", 150)
	args := map[string]any{"order_id": o.ID, "message": o.Message()}
	if via == orderflow.ChannelCall {
		kind = "call_business"
		args = map[string]any{"business": o.Business, "phone": b.Phone, "purpose": trimRunes(o.Details(), 70), "on_behalf_of": o.Name, "time": o.Time, "hours": b.Hours}
		head.WriteString("\n📞 Звоню по " + b.Phone + "\nЦель: " + o.Details())
	} else {
		head.WriteString("\n✉️ Пишу в WhatsApp " + b.Phone + " (нужен звонок — ответьте «позвонить»)")
		head.WriteString("\nСообщение:\n«" + o.Message() + "»")
	}
	f.say(ctx, o.Chat, head.String())
	raw, _ := json.Marshal(args)
	if kind == "call_business" {
		if summary, err = f.a.agent.ConfirmSummary(ctx, kind, o.Chat, raw); err != nil {
			return err
		}
	}
	return f.a.confirm.Propose(ctx, o.Chat, orderFlowCtx{o}.groupMessage(), kind, summary, "", raw)
}

// otherBranch drops the current branch and shows the rest of the chain.
func (f *orderFlowManager) otherBranch(ctx context.Context, o orderflow.Order) error {
	var rest []orderflow.Branch
	for _, b := range o.Branches {
		if o.Branch == nil || b.Label() != o.Branch.Label() {
			rest = append(rest, b)
		}
	}
	if len(rest) == 0 {
		f.say(ctx, o.Chat, "Других точек "+o.Business+" в справочнике нет. Могу позвонить им или поискать похожее место.")
		return nil
	}
	if o.ThreadID != "" {
		_, _ = f.a.outreach.Close(o.Chat, o.ThreadID, "cancelled", "выбрали другую точку")
	}
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error {
		o.Branches, o.Branch, o.ThreadID, o.Status = rest, nil, "", orderflow.ChoosingBranch
		o.Reminded, o.ZizCount, o.FirstSentAt, o.LastZizAt = false, 0, time.Time{}, time.Time{}
		return nil
	})
	if err != nil {
		return err
	}
	return f.showBranches(ctx, o, nil)
}

func trimRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// fromBlockedSite turns a site that needs a login/CAPTCHA/payment into the
// branch choice in the same chat. false when no branch is found — the
// caller falls back to the private handoff offer.
func (f *orderFlowManager) fromBlockedSite(ctx context.Context, l orderLink) bool {
	chat, author, name := l.owner, l.owner, ""
	if l.group != nil {
		chat, author, name = l.group.GroupID, l.group.Author.ID, l.group.Author.Name
	}
	branches, city, err := f.a.agent.ChainBranches(ctx, chat, l.order.Business, nil)
	if err != nil || len(branches) == 0 {
		f.a.log.Info("order flow: no branches for blocked site", "business", l.order.Business, "err", err)
		return false
	}
	o := orderflow.Order{Chat: chat, Author: author, AuthorName: name, Business: l.order.Business, City: city, Branches: branches,
		Item: l.order.Item, Quantity: l.order.Quantity, Date: l.order.Date, Time: l.order.Time, Fulfillment: l.order.Fulfillment, Name: l.order.Name}
	if l.group != nil {
		o.Channel, o.GroupTitle = l.group.Channel, l.group.GroupTitle
	}
	f.say(ctx, chat, "На сайте "+l.order.Business+" без входа не заказать — оформлю напрямую через их WhatsApp.")
	if err := f.BeginOrder(ctx, l.group, o); err != nil {
		f.a.log.Warn("order flow: begin from blocked site", "err", err)
		return false
	}
	return true
}
