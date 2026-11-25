package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
)

var errNoTickets = errors.New("[internal note — do not quote, reply in the user's language] live operators aren't set up on the server")

func ticketTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "escalate_to_human", Description: "Передать сложное дело живому оператору ТОЛЬКО после явного согласия человека в этом сообщении. summary и tried — единственные данные, которые увидит оператор; не передавай память или всю историю. Сначала кратко покажи человеку эти поля, затем после его «да» вызывай инструмент.", InputSchema: schema(`{"type":"object","required":["summary","tried"],"properties":{"summary":{"type":"string"},"tried":{"type":"string"},"urgency":{"type":"string","enum":["low","normal","high"]},"task_id":{"type":"string"}}}`)}, run: runEscalateToHuman},
	}
}
func runEscalateToHuman(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Summary, Tried, Urgency, TaskID string `json:",omitempty"`
	}
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.tickets == nil {
		return nil, errNoTickets
	}
	if strings.TrimSpace(p.Summary) == "" || strings.TrimSpace(p.Tried) == "" {
		return nil, errors.New("summary and tried are required")
	}
	if old, ok := a.tickets.OpenFor(tc.handle); ok {
		return old, nil
	}
	if p.TaskID != "" {
		t, e := ownedTask(a, tc.handle, p.TaskID)
		if e != nil {
			return nil, e
		}
		if task.Terminal(t.Status) {
			return nil, errors.New("cannot escalate a closed task")
		}
	}
	out, e := a.tickets.Create(ticket.Ticket{Owner: tc.handle, Summary: strings.TrimSpace(p.Summary), Context: strings.TrimSpace(p.Tried), Urgency: p.Urgency, TaskID: p.TaskID})
	if e == nil && p.TaskID != "" {
		e = a.tasks.AddLink(p.TaskID, task.LinkTicket, out.ID)
	}
	return out, e
}
