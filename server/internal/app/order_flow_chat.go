package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/outreach"
)

// venueReply handles a venue's WhatsApp answer in an order thread. false
// means the message is unclear and goes to the model the usual way.
func (f *orderFlowManager) venueReply(ctx context.Context, t outreach.Thread, text string) bool {
	o, ok := f.store.ByThread(t.ID)
	if !ok || !o.Open() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	text = strings.TrimSpace(text)
	rep := orderflow.Classify(text)
	now := f.a.now()
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.LastBusiness, o.LastBusinessAt = text, now; return nil })
	if err != nil {
		return false
	}
	switch rep.Kind {
	case orderflow.ReplyConfirmed:
		f.confirmed(ctx, o, text)
	case orderflow.ReplyQuestion:
		f.venueQuestion(ctx, o, text, rep.Personal)
	case orderflow.ReplyPrepayment:
		o, _ = f.store.Update(o.ID, func(o *orderflow.Order) error {
			o.Status, o.Prepayment, o.Amount = orderflow.Prepayment, text, rep.Amount
			return nil
		})
		amount := ""
		if rep.Amount != "" {
			amount = " " + rep.Amount
		}
		f.say(ctx, o.Chat, fmt.Sprintf("%s%s просит предоплату%s. Как прислали: «%s»\nЯ не плачу и не перевожу деньги — оплата за вами. Оплатите — напишите «оплатил», я передам им.",
			address(o), o.Business, amount, text))
	case orderflow.ReplyDeclined:
		o, _ = f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status = orderflow.Declined; return nil })
		_, _ = f.a.outreach.Close(o.Chat, o.ThreadID, "declined", text)
		f.say(ctx, o.Chat, fmt.Sprintf("%s не смогут: «%s».", o.Business, text))
		if len(o.Branches) > 1 {
			o.ThreadID = "" // already closed as declined
			_ = f.otherBranch(ctx, o)
		}
	default:
		return false
	}
	return true
}

func (f *orderFlowManager) venueQuestion(ctx context.Context, o orderflow.Order, text string, personal bool) {
	private := personal && o.InGroup()
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error {
		o.Status, o.Question, o.AskedPrivately = orderflow.Question, text, private
		return nil
	})
	if err != nil {
		return
	}
	if !private {
		f.say(ctx, o.Chat, fmt.Sprintf("%s%s спрашивают: «%s»\nЧто ответить?", address(o), o.Business, text))
		return
	}
	where := o.Chat
	if o.GroupTitle != "" {
		where = "«" + o.GroupTitle + "»"
	}
	if err := f.r.Send(ctx, o.Author, i18n.T(f.a.userLang(o.Author), "order.private_question", o.Business, where, text)); err != nil {
		f.a.log.Warn("order flow: private question", "err", err)
	}
	who := strings.TrimSuffix(address(o), ", ")
	if who == "" {
		who = "автора заказа"
	}
	f.say(ctx, o.Chat, fmt.Sprintf("%s просят контакт для заказа — спросил %s в личке, чтобы не писать номер в группу.", o.Business, who))
}

// confirmed closes the venue chat, tells the chat and puts the pickup into
// the author's calendar with a reminder on the day.
func (f *orderFlowManager) confirmed(ctx context.Context, o orderflow.Order, text string) {
	line := o.ConfirmedLine()
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status, o.Summary = orderflow.Confirmed, line; return nil })
	if err != nil {
		return
	}
	_, _ = f.a.outreach.Close(o.Chat, o.ThreadID, "confirmed", line)
	extra := f.schedule(ctx, o)
	f.say(ctx, o.Chat, line+extra)
}

func (f *orderFlowManager) schedule(ctx context.Context, o orderflow.Order) string {
	loc := f.a.cfg.Location
	day, err := time.ParseInLocation("2006-01-02", o.Date, loc)
	if err != nil {
		return ""
	}
	start := day.Add(12 * time.Hour)
	if t, err := time.ParseInLocation("2006-01-02 15:04", o.Date+" "+o.Time, loc); err == nil {
		start = t
	}
	addr, title := "", "Забрать: "+o.Item+" — "+o.Business
	if o.Branch != nil {
		addr = o.Branch.Address
	}
	var done []string
	if _, err := f.a.agent.ScheduleEvent(ctx, o.Author, title, addr, start, start.Add(30*time.Minute), o.Details()); err == nil {
		done = append(done, "календарь")
	} else {
		f.a.log.Info("order flow: calendar", "err", err)
	}
	remind := day.Add(9 * time.Hour)
	if !remind.After(f.a.now()) {
		remind = start.Add(-2 * time.Hour)
	}
	if remind.After(f.a.now()) {
		text := fmt.Sprintf("Сегодня %s в %s: %s", strings.TrimSpace(o.Fulfillment), start.Format("15:04"), strings.TrimPrefix(title, "Забрать: "))
		if addr != "" {
			text += ", " + addr
		}
		if _, err := f.a.store.AddReminder(o.Author, remind, text); err == nil {
			done = append(done, "напоминание в день самовывоза")
		}
	}
	if len(done) == 0 {
		return ""
	}
	who := "Добавил"
	if o.InGroup() && o.AuthorName != "" {
		who = o.AuthorName + ", добавил тебе"
	}
	return "\n" + who + ": " + strings.Join(done, " и ") + "."
}

// chatMessage runs before the model for a message in an order's chat:
// «что там с тортом?» from anyone gets the status; the author's answer to
// the venue's question/prepayment, a new time, or «позвонить» moves the
// order on. true means the message is handled.
func (f *orderFlowManager) chatMessage(ctx context.Context, chat, author, text string, addressed bool) bool {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "[") {
		return false // a resolved card note, not the person's words
	}
	active := f.store.Active(chat)
	if len(active) == 0 {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range active {
		if orderflow.IsStatusQuery(text, o, addressed) {
			f.say(ctx, chat, orderflow.StatusText(o, f.a.cfg.Location))
			return true
		}
	}
	if o, ok := f.store.WaitingAuthor(chat, author); ok {
		return f.authorAnswer(ctx, o, text)
	}
	if f.choosingMessage(ctx, chat, author, text) {
		return true
	}
	if o, ok := f.store.AwaitingConfirm(chat, author); ok && wantsCall(text) && o.Via != orderflow.ChannelCall {
		if err := f.propose(ctx, o, orderflow.ChannelCall); err != nil {
			f.a.log.Warn("order flow: call card", "err", err)
			return false
		}
		return true
	}
	return false
}

// privateMessage takes the author's DM answer to a personal question
// (a phone for the venue) asked about a group order.
func (f *orderFlowManager) privateMessage(ctx context.Context, author, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "[") || strings.HasSuffix(text, "?") {
		return false
	}
	o, ok := f.store.WaitingPrivately(author)
	if !ok {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.forward(ctx, o, text) {
		return false
	}
	_ = f.r.Send(ctx, author, i18n.T(f.a.userLang(author), "order.private_forwarded", o.Business))
	f.say(ctx, o.Chat, strings.TrimSuffix(address(o), ", ")+" ответил "+o.Business+" в личке ✅ Ждём их ответа.")
	return true
}

func (f *orderFlowManager) authorAnswer(ctx context.Context, o orderflow.Order, text string) bool {
	if o.Status == orderflow.NeedTime {
		at := orderflow.ParseTime(text)
		if at == "" {
			return false
		}
		o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.Time = at; return nil })
		if err != nil || o.Branch == nil {
			return false
		}
		if closed, _ := agent.OrderHoursCheck(o.Branch.Hours, at); closed != "" {
			f.say(ctx, o.Chat, addressed(o, closed))
			return true
		}
		if err := f.propose(ctx, o, orderflow.ChannelWhatsApp); err != nil {
			f.a.log.Warn("order flow: card after new time", "err", err)
			return false
		}
		return true
	}
	if strings.HasSuffix(text, "?") {
		return false // a question to Ziz, not the answer for the venue
	}
	out := text
	if o.Status == orderflow.Prepayment && paidWords(text) {
		out = "Предоплату оплатили. Подтвердите, пожалуйста, заказ."
	}
	if !f.forward(ctx, o, out) {
		return false
	}
	f.say(ctx, o.Chat, "Передал "+o.Business+" ✅ Жду их ответа.")
	return true
}

// forward sends the author's words to the venue and waits for it again.
func (f *orderFlowManager) forward(ctx context.Context, o orderflow.Order, text string) bool {
	if o.ThreadID == "" {
		return false
	}
	if _, err := f.a.outreach.Reply(ctx, o.Chat, o.ThreadID, text); err != nil {
		f.a.log.Warn("order flow: reply to venue", "order", o.ID, "err", err)
		f.say(ctx, o.Chat, "Не получилось передать "+o.Business+": "+err.Error())
		return true
	}
	now := f.a.now()
	_, _ = f.store.Update(o.ID, func(o *orderflow.Order) error {
		o.Status, o.Question, o.AskedPrivately = orderflow.Sent, "", false
		o.LastZizAt, o.ZizCount, o.Reminded = now, o.ZizCount+1, false
		return nil
	})
	return true
}

func wantsCall(text string) bool {
	t := strings.ToLower(text)
	return strings.Contains(t, "позвон") || strings.Contains(t, "звонок") || strings.Contains(t, "қоңырау")
}

func paidWords(text string) bool {
	t := strings.ToLower(text)
	for _, w := range []string{"оплатил", "оплачено", "перевел", "перевёл", "скинул", "отправил", "төледім"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}
