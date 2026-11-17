package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
)

func ticketIDFromText(text string) string {
	for _, part := range strings.Fields(text) {
		if strings.HasPrefix(part, "#t_") {
			return strings.TrimPrefix(part, "#")
		}
	}
	return ""
}

func (a *app) watchTickets(ctx context.Context, d *dispatcher, r router) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	a.tickTickets(ctx, d, r)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickTickets(ctx, d, r)
	}
}
func (a *app) tickTickets(ctx context.Context, d *dispatcher, r router) {
	if a.tickets == nil {
		return
	}
	for _, t := range a.tickets.Unannounced() {
		a.sendTicketToOperators(ctx, r, t, false)
	}
	for _, t := range a.tickets.UnclaimedBefore(a.now().Add(-10 * time.Minute)) {
		a.sendTicketToOperators(ctx, r, t, true)
	}
}
func (a *app) sendTicketToOperators(ctx context.Context, r router, t ticket.Ticket, reminder bool) {
	prefix := "🆕 Новая заявка"
	if reminder {
		prefix = "⏰ Заявку пока никто не взял"
	}
	text := fmt.Sprintf("%s #%s\n%s\n\nЧто уже пробовал Ziz: %s\nСрочность: %s\n\n/take %s — взять\nОтветьте реплаем с #%s, /done #%s итог, /cancel #%s", prefix, t.ID, t.Summary, t.Context, firstNonEmpty(t.Urgency, "normal"), t.ID, t.ID, t.ID, t.ID)
	if id, ok := strings.CutPrefix(a.cfg.OperatorChat, "tg:"); ok && r.tg != nil && !reminder {
		if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
			if err := r.tg.SendInline(ctx, chatID, text, "Взять", "ticket_take:"+t.ID); err != nil {
				a.log.Warn("ticket: send group", "id", t.ID, "err", err)
			}
			return
		}
	}
	if err := r.Send(ctx, a.cfg.OperatorChat, text); err != nil {
		a.log.Warn("ticket: send group", "id", t.ID, "err", err)
	}
}
func firstNonEmpty(s, def string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return def
}

// operatorMessage accepts only operators whitelisted in configuration. It
// never uses user memory: group traffic has ticket summary/context only.
func (a *app) operatorMessage(ctx context.Context, d *dispatcher, r router, operator, text string) {
	if _, ok := a.cfg.Operators[operator]; !ok {
		a.log.Warn("ticket: unauthorized operator", "from", operator)
		return
	}
	if a.handleOnboardingOperator(ctx, r, operator, a.cfg.OperatorChat, text) {
		return
	}
	parts := strings.Fields(text)
	if len(parts) < 2 {
		return
	}
	id := strings.TrimPrefix(parts[1], "#")
	switch parts[0] {
	case "/take":
		t, e := a.tickets.Take(id, operator)
		if e != nil {
			_ = r.Send(ctx, a.cfg.OperatorChat, "Не получилось взять #"+id+": "+e.Error())
			return
		}
		_ = r.Send(ctx, t.Owner, "👤 Оператор "+a.operatorName(operator)+" взял заявку. Можно писать сюда.")
	case "/done", "/cancel":
		t, e := a.tickets.Get(id)
		if e != nil {
			return
		}
		if t.Operator != "" && t.Operator != operator {
			return
		}
		summary := strings.TrimSpace(strings.TrimPrefix(text, parts[0]+" "+parts[1]))
		status := ticket.StatusDone
		if parts[0] == "/cancel" {
			status = ticket.StatusCancelled
		}
		t, e = a.tickets.Close(id, status, summary)
		if e != nil {
			return
		}
		_ = r.Send(ctx, t.Owner, "👤 Оператор "+a.operatorName(operator)+": "+firstNonEmpty(summary, "Заявка закрыта.")+"\nОцените помощь от 1 до 5: /rate "+id+" <оценка>")
		if t.TaskID != "" {
			a.advanceTask(ctx, d, t.TaskID, "оператор закрыл заявку: "+summary)
		}
	case "/note":
		t, e := a.tickets.Get(id)
		if e != nil || (t.Operator != "" && t.Operator != operator) {
			return
		}
		body := strings.TrimSpace(strings.TrimPrefix(text, parts[0]+" "+parts[1]))
		if body == "" {
			return
		}
		_, _ = a.tickets.AddMessage(t.ID, ticket.Message{From: operator, Text: body, Internal: true})
		_ = r.Send(ctx, a.cfg.OperatorChat, "Заметка сохранена для #"+t.ID)
	case "/ask":
		t, e := a.tickets.Get(id)
		if e != nil || (t.Operator != "" && t.Operator != operator) {
			return
		}
		_ = r.Send(ctx, a.cfg.OperatorChat, "#"+t.ID+"\nСуть: "+t.Summary+"\nЧто уже пробовал Ziz: "+t.Context)
	case "/return":
		t, e := a.tickets.ReturnToAI(id, operator)
		if e != nil {
			return
		}
		_ = r.Send(ctx, t.Owner, "🤖 Я снова на связи. Продолжим отсюда?")
	default:
		if strings.HasPrefix(parts[0], "#") {
			t, e := a.tickets.Get(strings.TrimPrefix(parts[0], "#"))
			if e != nil || t.Operator != operator {
				return
			}
			body := strings.TrimSpace(strings.TrimPrefix(text, parts[0]))
			if body == "" {
				return
			}
			_, _ = a.tickets.AddMessage(t.ID, ticket.Message{From: operator, Text: body})
			_ = r.Send(ctx, t.Owner, "👤 Оператор "+a.operatorName(operator)+": "+body)
		}
	}
}

func (a *app) operatorName(handle string) string {
	if name := strings.TrimSpace(a.cfg.Operators[handle]); name != "" {
		return name
	}
	return "оператор"
}
func (a *app) routeTicketOwner(ctx context.Context, r router, handle, text string) bool {
	if a.tickets == nil {
		return false
	}
	if strings.HasPrefix(text, "/rate ") {
		p := strings.Fields(text)
		if len(p) == 3 {
			var n int
			if _, e := fmt.Sscanf(p[2], "%d", &n); e == nil {
				if _, e := a.tickets.Rate(handle, p[1], n); e != nil {
					_ = r.Send(ctx, handle, "Не удалось сохранить оценку: "+e.Error())
					return true
				}
				_ = r.Send(ctx, handle, "Спасибо за оценку!")
				return true
			}
		}
	}
	t, ok := a.tickets.OpenFor(handle)
	if !ok {
		return false
	}
	if t.Operator == "" {
		return false
	}
	_, e := a.tickets.AddMessage(t.ID, ticket.Message{From: handle, Text: text})
	if e != nil {
		return false
	}
	_ = r.Send(ctx, a.cfg.OperatorChat, "#"+t.ID+" — сообщение человека:\n"+text)
	return true
}

var _ = task.LinkTicket
