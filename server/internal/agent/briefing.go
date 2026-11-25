package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// briefingTools are kept separate from tools.go's grab-bag: set_briefing
// (schedule) and send_briefing_now (right now) are easy for a model to
// conflate, so their descriptions explicitly point at each other — bug fix,
// see docs/tasks/HANDOFF.md.
func briefingTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "set_briefing",
				Description: "Включить/изменить время ПО РАСПИСАНИЮ или выключить утренний брифинг (погода, воздух, курс валют, напоминания на сегодня). " +
					"Вызывай только когда человек называет время («присылай в 8:00», «каждое утро») или соглашается на твоё предложение расписания. " +
					"Если просят брифинг без времени («пришли брифинг», «какая сводка на сегодня») — это send_briefing_now, не этот инструмент.",
				InputSchema: schema(`{"type":"object","required":["time"],"properties":{
					"time":{"type":"string","description":"время HH:MM, например «08:00»; «off» — выключить"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Time string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				v := strings.TrimSpace(p.Time)
				if strings.EqualFold(v, "off") || strings.EqualFold(v, "выкл") {
					v = ""
				}
				if err := a.store.SetBriefingTime(tc.handle, v); err != nil {
					return nil, err
				}
				if v == "" {
					return "[internal note — do not quote, reply in the user's language] briefing is off", nil
				}
				return "[internal note — do not quote, reply in the user's language] briefing is on at " + v, nil
			},
		},
		{
			def: claude.Tool{
				Name: "send_briefing_now",
				Description: "Прислать утренний брифинг (погода, воздух, курс, напоминания на сегодня) ПРЯМО СЕЙЧАС, отдельным сообщением. " +
					"Вызывай, когда человек просит брифинг без указания времени («пришли брифинг», «какая сводка на сегодня», " +
					"«что по погоде и курсу» одним разом). Если человек хочет получать его САМ по расписанию («присылай каждое утро в 8:00») — " +
					"это set_briefing, не этот инструмент. Брифинг уже уходит отдельным сообщением — не повторяй его содержимое в своём ответе, " +
					"только коротко подтверди (например «готово ✅»).",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.briefingSender == nil {
					text, err := a.Briefing(ctx, tc.handle)
					if err != nil {
						return nil, err
					}
					return map[string]any{"text": text, "note": "[internal note — do not quote, reply in the user's language] send this text to the person as a regular message"}, nil
				}
				if err := a.briefingSender.SendBriefingNow(ctx, tc.handle); err != nil {
					return nil, err
				}
				return map[string]any{"sent": true, "note": "[internal note — do not quote, reply in the user's language] briefing was already sent as a separate message; don't retell it, just confirm briefly"}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "briefing_offered",
				Description: "Вызови сразу после того, как ты предложил человеку утренний брифинг (согласился он или нет) — чтобы не предлагать повторно.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				return "ok", a.store.MarkBriefingOffered(tc.handle)
			},
		},
	}
}
