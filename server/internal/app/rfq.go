package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/rfq"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/voice"
)

// rfqManager is the task-16 bridge between the pure RFQ store and external
// channels. A single instance owns delivery, incoming routes, call results
// and the deadline watcher; the agent reaches it through agent.RFQActions.
type rfqManager struct {
	a      *app
	d      *dispatcher
	r      router
	rich   *richManager
	groups *groupManager

	extract func(context.Context, rfq.Brief, rfq.Venue, string, string) (rfq.Quote, error)
}

func newRFQManager(a *app, d *dispatcher, r router, rich *richManager, groups *groupManager) *rfqManager {
	m := &rfqManager{a: a, d: d, r: r, rich: rich, groups: groups}
	m.extract = a.agent.ExtractQuote
	return m
}

func (m *rfqManager) RequestQuotes(ctx context.Context, owner string, brief rfq.Brief, venues []rfq.Venue) (rfq.RFQ, error) {
	if m.a.rfqs == nil || m.a.tasks == nil {
		return rfq.RFQ{}, errors.New("[internal note — do not quote, reply in the user's language] quote comparison not configured")
	}
	if m.a.outreach == nil && m.a.calls == nil {
		return rfq.RFQ{}, errors.New("[internal note — do not quote, reply in the user's language] need WhatsApp or phone for requesting quotes")
	}
	goal := fmt.Sprintf("выбрать место на %d человек %s в %s", brief.People, brief.Date, brief.Time)
	tk, err := m.a.tasks.CreateRFQ(owner, goal, []task.Step{{Text: "Разослать запросы"}, {Text: "Собрать ответы"}, {Text: "Сравнить варианты"}, {Text: "Забронировать выбранное"}})
	if err != nil {
		return rfq.RFQ{}, err
	}
	r, err := m.a.rfqs.Create(owner, brief, venues, m.a.now().Add(m.a.cfg.RFQTimeout), tk.ID)
	if err != nil {
		_, _ = m.a.tasks.Cancel(tk.ID, "не удалось создать запрос предложений")
		return rfq.RFQ{}, err
	}

	for _, v := range r.Venues {
		var startErr error
		switch {
		case v.WhatsApp != "" && m.a.outreach != nil:
			startErr = m.startWhatsApp(ctx, r, v)
		case v.Phone != "" && m.a.calls != nil:
			startErr = m.startCall(r, v, false)
		default:
			_, startErr = m.a.rfqs.MarkVenue(r.ID, v.ID, rfq.VenueNoAnswer)
		}
		if startErr != nil {
			m.a.log.Warn("rfq: start venue", "rfq", r.ID, "venue", v.Name, "err", startErr)
			_, _ = m.a.rfqs.MarkVenue(r.ID, v.ID, rfq.VenueNoAnswer)
		}
	}
	latest, err := m.a.rfqs.Get(owner, r.ID)
	if err != nil {
		return rfq.RFQ{}, err
	}
	m.updateTask(latest, task.StatusWaitingExternal, 1, "жду ответы заведений")
	return latest, nil
}

func (m *rfqManager) Status(owner, id string) (rfq.RFQ, error) { return m.a.rfqs.Get(owner, id) }

func (m *rfqManager) Choose(ctx context.Context, owner, id, venue string) (rfq.RFQ, error) {
	before, selected, err := m.a.rfqs.Venue(owner, id, venue)
	if err != nil {
		return rfq.RFQ{}, err
	}
	if selected.ThreadID == "" && selected.Phone == "" {
		return rfq.RFQ{}, errors.New("у выбранного места нет способа подтвердить бронь")
	}
	r, selected, err := m.a.rfqs.Choose(owner, id, venue)
	if err != nil {
		return rfq.RFQ{}, err
	}
	for _, v := range before.Venues {
		if v.ID == selected.ID || v.ThreadID == "" || m.a.outreach == nil {
			continue
		}
		_, _ = m.a.outreach.Reply(ctx, owner, v.ThreadID, "Спасибо за ответ! Выбрали другое место, поэтому отменяем запрос.")
		_, _ = m.a.outreach.Close(owner, v.ThreadID, "cancelled", "выбрали другое место")
	}
	if selected.ThreadID != "" && m.a.outreach != nil {
		if _, err := m.a.outreach.Reply(ctx, owner, selected.ThreadID, bookingMessage(r, selected)); err != nil {
			return rfq.RFQ{}, err
		}
	} else if err := m.startCall(r, selected, true); err != nil {
		return rfq.RFQ{}, err
	}
	m.updateTask(r, task.StatusWaitingExternal, 3, "жду подтверждение брони выбранного места")
	return r, nil
}

func (m *rfqManager) Cancel(ctx context.Context, owner, id string) (rfq.RFQ, error) {
	r, err := m.a.rfqs.Cancel(owner, id)
	if err != nil {
		return rfq.RFQ{}, err
	}
	if m.a.outreach != nil {
		for _, v := range r.Venues {
			if v.ThreadID == "" {
				continue
			}
			_, _ = m.a.outreach.Reply(ctx, owner, v.ThreadID, "Спасибо! Клиент пока отменил поиск, поэтому закрываем запрос.")
			_, _ = m.a.outreach.Close(owner, v.ThreadID, "cancelled", "запрос предложений отменён")
		}
	}
	if r.TaskID != "" {
		_, _ = m.a.tasks.Cancel(r.TaskID, "запрос предложений отменён")
	}
	return r, nil
}

func (m *rfqManager) startWhatsApp(ctx context.Context, r rfq.RFQ, v rfq.Venue) error {
	t, err := m.a.outreach.StartRFQ(ctx, r.Owner, v.Name, v.WhatsApp, "запрос предложения: "+briefLine(r.Brief), firstMessage(r, v), v.Number)
	if err != nil {
		return err
	}
	if _, err := m.a.rfqs.SetVenueContact(r.ID, v.ID, "whatsapp", t.ID, ""); err != nil {
		return err
	}
	return m.a.tasks.AddLink(r.TaskID, task.LinkOutreach, t.ID)
}

func (m *rfqManager) startCall(r rfq.RFQ, v rfq.Venue, booking bool) error {
	if m.a.calls == nil {
		return errors.New("[internal note — do not quote, reply in the user's language] phone calls not configured")
	}
	if !booking && !venueOpenNow(v.Hours, m.a.now().In(m.a.cfg.Location)) {
		_, err := m.a.rfqs.MarkVenue(r.ID, v.ID, rfq.VenueDeferred)
		return err
	}
	if !m.a.allowCall(r.Owner) {
		return errors.New("[internal note — do not quote, reply in the user's language] daily call limit reached")
	}
	kind := "quote"
	if booking {
		kind = "booking"
	}
	ref := "rfq:" + r.ID + ":" + v.ID + ":" + kind
	if _, err := m.a.rfqs.SetVenueContact(r.ID, v.ID, "call", "", ref); err != nil {
		return err
	}
	purpose := "Узнать условия: " + briefLine(r.Brief)
	if booking {
		purpose = "Подтвердить бронь: " + briefLine(r.Brief)
	}
	_, err := m.a.calls.Start(m.d.ctx, voice.Request{Owner: r.Owner, Business: v.Name, Phone: v.Phone, Purpose: purpose, Ref: ref},
		func(req voice.Request, res voice.Result) { m.HandleCall(m.d.ctx, req, res) })
	if err != nil {
		return err
	}
	m.a.markCallSent(r.Owner)
	return m.a.tasks.AddLink(r.TaskID, task.LinkCall, ref)
}

// HandleOutreach records a business reply before generic task handling sees
// it. Returning true means the RFQ pipeline has consumed the message.
func (m *rfqManager) HandleOutreach(ctx context.Context, threadID, raw string) bool {
	r, v, ok := m.a.rfqs.FindByThread(threadID)
	if !ok {
		return false
	}
	if r.Status == rfq.StatusChosen {
		if v.ID == r.ChosenID && r.TaskID != "" {
			m.a.advanceTask(ctx, m.d, r.TaskID, "выбранное заведение «"+v.Name+"» ответило на подтверждение брони: «"+strings.TrimSpace(raw)+"»")
		}
		return true
	}
	m.recordReply(ctx, r, v, "whatsapp", raw)
	return true
}

// HandleCall performs the equivalent routing for call_business results.
func (m *rfqManager) HandleCall(ctx context.Context, req voice.Request, res voice.Result) bool {
	r, v, ok := m.a.rfqs.FindByCallRef(req.Ref)
	if !ok {
		return false
	}
	if strings.HasSuffix(req.Ref, ":booking") {
		if res.Status == "confirmed" && res.StartsAt != "" {
			m.a.scheduleCallEvent(ctx, req, res)
		}
		status, done := task.StatusWaitingUser, 3
		if res.Status == "confirmed" {
			status, done = task.StatusDone, 4
		}
		m.updateTask(r, status, done, "результат брони: "+res.Summary)
		_ = m.send(ctx, r.Owner, "Звонок в «"+v.Name+"» завершён: "+res.Summary)
		return true
	}
	if res.Status == "no_answer" || res.Status == "failed" {
		updated, err := m.a.rfqs.MarkVenue(r.ID, v.ID, rfq.VenueNoAnswer)
		if err == nil {
			m.maybeCompare(ctx, updated)
		}
		return true
	}
	raw := res.Summary
	for _, line := range res.Transcript {
		raw += "\n" + line.Who + ": " + line.Text
	}
	m.recordReply(ctx, r, v, "call", raw)
	return true
}

func (m *rfqManager) recordReply(ctx context.Context, r rfq.RFQ, v rfq.Venue, channel, raw string) {
	q, err := m.extract(ctx, r.Brief, v, channel, raw)
	if err != nil {
		m.a.log.Warn("rfq: structured quote extraction failed; using parser", "rfq", r.ID, "venue", v.Name, "err", err)
		q = rfq.ParseQuote(v.Name, channel, raw, m.a.now())
	}
	updated, err := m.a.rfqs.RecordQuote(r.ID, v.ID, q)
	if err != nil {
		m.a.log.Error("rfq: save quote", "rfq", r.ID, "venue", v.Name, "err", err)
		return
	}
	if question := rfq.NeedsFollowup(updated, venueByID(updated, v.ID), q); question != "" && channel == "whatsapp" && m.a.outreach != nil {
		if _, err := m.a.outreach.Reply(ctx, r.Owner, v.ThreadID, question); err == nil {
			updated, _ = m.a.rfqs.MarkFollowedUp(r.ID, v.ID)
		}
	}
	m.maybeCompare(ctx, updated)
}

func (m *rfqManager) maybeCompare(ctx context.Context, r rfq.RFQ) {
	if r.Status != rfq.StatusActive || !r.Settled() {
		return
	}
	m.sendComparison(ctx, r)
}

func (m *rfqManager) tick(ctx context.Context) {
	for _, r := range m.a.rfqs.Due(m.a.now()) {
		m.sendComparison(ctx, r)
	}
}

func (m *rfqManager) sendComparison(ctx context.Context, r rfq.RFQ) {
	updated, err := m.a.rfqs.MarkCompared(r.ID)
	if err != nil {
		m.a.log.Warn("rfq: mark compared", "rfq", r.ID, "err", err)
		return
	}
	m.updateTask(updated, task.StatusWaitingUser, 2, "сравнение отправлено, жду выбор")
	options := rfqComparison(updated)
	if isGroupHandle(updated.Owner) && m.groups != nil {
		m.sendGroupComparison(ctx, updated.Owner, options)
		return
	}
	if m.rich != nil {
		if err := m.rich.ShowOptions(ctx, updated.Owner, nil, options); err != nil {
			m.a.log.Warn("rfq: show comparison", "rfq", updated.ID, "err", err)
			_ = m.send(ctx, updated.Owner, options.Text())
		}
		return
	}
	_ = m.send(ctx, updated.Owner, options.Text())
}

func (m *rfqManager) sendGroupComparison(ctx context.Context, owner string, options rich.Options) {
	channel := ""
	switch {
	case strings.HasPrefix(owner, "tgg:"):
		channel = "telegram"
	case strings.HasPrefix(owner, "wag:"):
		channel = "whatsapp"
	case strings.HasPrefix(owner, "img:"):
		channel = "imessage"
	}
	msg := group.Message{Channel: channel, GroupID: owner}
	ch := m.groups.channel(channel)
	if ch == nil {
		return
	}
	_ = m.groups.reply(ctx, ch, msg, options.Text(), "")
	labels := make([]string, 0, 3)
	for _, item := range options.Items[:min(3, len(options.Items))] {
		labels = append(labels, item.Title)
	}
	if len(labels) >= 2 {
		_, _ = m.groups.CreatePoll(ctx, msg, "Голосуем за лучший вариант", labels, false)
	}
}

func (m *rfqManager) updateTask(r rfq.RFQ, status string, done int, note string) {
	if r.TaskID == "" || m.a.tasks == nil {
		return
	}
	_, err := m.a.tasks.Update(r.TaskID, func(t *task.Task) {
		t.Status = status
		for i := range t.Plan {
			t.Plan[i].Done = i < done
		}
		if note != "" {
			t.Notes = append(t.Notes, task.Note{At: m.a.now(), Text: note})
		}
	})
	if err != nil {
		m.a.log.Warn("rfq: update task", "rfq", r.ID, "err", err)
	}
}

func (m *rfqManager) send(ctx context.Context, owner, text string) error {
	if isGroupHandle(owner) && m.groups != nil {
		return m.groups.Send(ctx, owner, text)
	}
	return m.d.out.Send(ctx, owner, text)
}

func venueByID(r rfq.RFQ, id string) rfq.Venue {
	for _, v := range r.Venues {
		if v.ID == id {
			return v
		}
	}
	return rfq.Venue{}
}

func firstMessage(r rfq.RFQ, _ rfq.Venue) string {
	return "Здравствуйте! Пишу по поручению клиента. " + briefLine(r.Brief) + ". Подскажите, пожалуйста, свободна ли дата, стоимость на человека/итого, нужен ли депозит и какие условия по своему алкоголю, торту и музыке?"
}

func bookingMessage(r rfq.RFQ, v rfq.Venue) string {
	return "Спасибо! Выбираем «" + v.Name + "». Пожалуйста, подтвердите бронь: " + briefLine(r.Brief) + "."
}

func briefLine(b rfq.Brief) string {
	parts := []string{fmt.Sprintf("%s в %s, %d человек", b.Date, b.Time, b.People)}
	if b.Budget > 0 {
		parts = append(parts, fmt.Sprintf("бюджет до %d ₸", b.Budget))
	}
	if b.Area != "" {
		parts = append(parts, b.Area)
	}
	if b.Wishes != "" {
		parts = append(parts, b.Wishes)
	}
	return strings.Join(parts, ", ")
}

var hoursRE = regexp.MustCompile(`(\d{1,2}):(\d{2})\s*[–—-]\s*(\d{1,2}):(\d{2})`)

// venueOpenNow is intentionally conservative: an unknown or unparseable
// schedule means no automated call. This is better than disturbing a venue
// outside business hours.
func venueOpenNow(hours string, now time.Time) bool {
	m := hoursRE.FindStringSubmatch(hours)
	if len(m) == 0 {
		return false
	}
	toMinutes := func(h, min string) int {
		hour, _ := strconv.Atoi(h)
		minute, _ := strconv.Atoi(min)
		return hour*60 + minute
	}
	open, close := toMinutes(m[1], m[2]), toMinutes(m[3], m[4])
	current := now.Hour()*60 + now.Minute()
	if close <= open {
		return current >= open || current < close
	}
	return current >= open && current < close
}

// watchRFQ checks only the RFQ deadline. Per-venue replies are handled
// immediately by incoming/call callbacks, so a 30-second tick is enough.
func (a *app) watchRFQ(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.rfqManager.tick(ctx)
		}
	}
}
