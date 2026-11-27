package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/task"
)

// hold_for_me (задача 15): Ziz dials an organisation's call centre, walks
// the IVR, waits out the queue and — when a live operator answers — phones
// the person and bridges them together. The agent side only creates the
// hold deal and hands it to the app's HoldCaller; progress and the outcome
// come back later as task events (Advance), like call_business results.

// HoldCallRequest is what the hold_for_me tool asks the app layer to do.
// MyPhone is filled by the app from the person's saved number (set_my_phone);
// Phone may be empty when Business names a known call centre — the app then
// looks it up in data/callcenters.json.
type HoldCallRequest struct {
	Business, Phone, Goal, OnBehalf string
	TaskID                          string
}

// HoldCaller starts the hold call in the background. It returns the number
// actually dialled (in test mode that's the test number).
type HoldCaller func(ctx context.Context, owner string, req HoldCallRequest) (target string, err error)

// SetHoldCaller lets Ziz wait on hold for people (internal/app wires it).
func (a *Agent) SetHoldCaller(h HoldCaller) { a.holdCaller = h }

// HoldPlan is the fixed stage list a hold deal starts with — the live
// status widget renders these as ✅/⏳/◻️ while the call progresses.
func HoldPlan() []task.Step {
	return []task.Step{
		{Text: "Дозвониться в колл-центр"},
		{Text: "Пройти голосовое меню"},
		{Text: "Дождаться оператора"},
		{Text: "Соединить с тобой"},
	}
}

func holdTools() []tool {
	return []tool{{
		def: claude.Tool{
			Name: "hold_for_me",
			Description: "«Повиси на линии за меня»: Ziz звонит в колл-центр организации, сам проходит голосовое меню, ждёт оператора " +
				"(до часа, музыку пережидает молча), а когда отвечает живой человек — звонит собеседнику и соединяет их. " +
				"ТОЛЬКО номера организаций (колл-центры банков, операторов связи, авиакомпаний, гос-служб) — никогда не личные номера людей. " +
				"Нужен сохранённый номер собеседника (set_my_phone — вызови сам, если номера нет). " +
				"Прогресс (меню, очередь, оператор) и итог придут отдельными сообщениями — не жди их в этом же ответе.",
			InputSchema: schema(`{"type":"object","required":["business","goal"],"properties":{
				"business":{"type":"string","description":"организация, например «Kaspi» или «Казахтелеком»"},
				"phone":{"type":"string","description":"номер колл-центра +7…; можно не указывать для известных колл-центров — Ziz посмотрит в своём списке. Не выдумывай номер: возьми из запроса человека, find_places или веб-поиска"},
				"goal":{"type":"string","description":"что человеку нужно от оператора, например «поговорить про блокировку карты»"},
				"on_behalf_of":{"type":"string","description":"имя человека, по чьему поручению звоним"},
				"task_id":{"type":"string","description":"если это шаг существующего долгого дела — его id"}}}`),
		},
		run:            runHoldForMe,
		confirmSummary: holdForMeSummary,
	}}
}

// holdForMeSummary builds the confirmation card's text from the tool's own
// arguments (docs/security-audit-2026-11.md #9), never the model's words.
func holdForMeSummary(_ context.Context, _ *Agent, _ toolCtx, in json.RawMessage) (string, error) {
	var p struct{ Business, Goal string }
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	return truncateSummary(fmt.Sprintf("Повисеть на линии «%s»: %s", p.Business, p.Goal)), nil
}

func runHoldForMe(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Business, Phone, Goal string
		OnBehalfOf            string `json:"on_behalf_of"`
		TaskID                string `json:"task_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.holdCaller == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] 'hold for me' is not available here (telephony not configured)")
	}
	if a.tasks == nil {
		return nil, errNoTasks
	}
	business, goal := strings.TrimSpace(p.Business), strings.TrimSpace(p.Goal)
	if business == "" || goal == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] need business and goal")
	}
	if a.store.User(tc.handle, 0).Phone == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] no saved phone number — ask for the number and call set_my_phone, otherwise there's no one to connect to")
	}

	taskID := strings.TrimSpace(p.TaskID)
	created := false
	if taskID == "" {
		t, err := a.tasks.CreateHold(tc.handle, "Дозвониться в «"+business+"»: "+goal, HoldPlan())
		if err != nil {
			return nil, err
		}
		taskID, created = t.ID, true
	}

	target, err := a.holdCaller(ctx, tc.handle, HoldCallRequest{
		Business: business, Phone: strings.TrimSpace(p.Phone), Goal: goal, OnBehalf: strings.TrimSpace(p.OnBehalfOf), TaskID: taskID,
	})
	if err != nil {
		if created {
			_, _ = a.tasks.Cancel(taskID, "звонок не начался: "+err.Error())
		}
		return nil, err
	}
	return map[string]any{"task_id": taskID, "target": target,
		"note": "[internal note — do not quote, reply in the user's language] the call has started in the background; tell the person briefly that you're calling and will connect them when the operator answers — progress will come separately"}, nil
}
