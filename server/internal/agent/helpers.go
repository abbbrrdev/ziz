package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/helpers"
)

// HelperActions is implemented by internal/app's helper manager. It builds
// the public /h/<slug> URL itself (same idea as internal/sites.Result.URL)
// so the model never constructs a link by hand. Photo check-ins (a meal
// photo) never go through the model at all — internal/app/photo_ingress.go
// classifies and logs them directly, see docs/architecture/helpers.md.
type HelperActions interface {
	CreateFromTemplate(ctx context.Context, owner string, kind helpers.Kind) (helpers.Helper, string, error)
	CreateCustom(ctx context.Context, owner, name, icon, goal, instructions string, checkinTimes []string, weekdays []int) (helpers.Helper, string, error)
	List(owner string) []helpers.Helper
	URL(slug string) string
	SetPaused(owner, id string, paused bool) error
	Delete(owner, id string) error
	Log(owner, id, text string, done bool) (helpers.Entry, error)
}

// SetHelperActions enables helper_create/helper_list/helper_pause/
// helper_delete/helper_log. Tool definitions are only registered once app
// has decided ZIZ_HELPERS=on and calls this — same pattern as sites/watch.
func (a *Agent) SetHelperActions(actions HelperActions) {
	a.helperActions = actions
	if a.helperToolsRegistered {
		return
	}
	for _, t := range helperTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.helperToolsRegistered = true
}

var errNoHelpers = errors.New("[internal note — do not quote, reply in the user's language] mini-helpers are disabled (requires ZIZ_HELPERS=on)")

func helperTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "helper_create",
				Description: "Завести личного мини-помощника по стартовому шаблону (template: meal — трекер питания, gym — напарник " +
					"по залу, focus — фокус-спринты) или свой из описания человека (без template, заполни name/icon/goal/instructions/ " +
					"checkin_times сам по тому, что он сказал). instructions — короткая фраза, которую Ziz скажет на каждом чек-ине " +
					"(«Как сегодня зал?», «Готов начать спринт?»), без осуждения и жёстких норм. Возвращает готовую ссылку на страницу " +
					"прогресса (url) — пришли её отдельной строкой голым URL, без markdown-ссылки [текст](url) и без другого текста на той " +
					"же строке (как connect_url): подтверждение «Готово» напиши отдельной строкой до или после, не на одной строке со ссылкой.",
				InputSchema: schema(`{"type":"object","properties":{
					"template":{"type":"string","enum":["meal","gym","focus"]},
					"name":{"type":"string"},
					"icon":{"type":"string","description":"один эмодзи"},
					"goal":{"type":"string"},
					"instructions":{"type":"string","description":"что Ziz скажет на чек-ине"},
					"checkin_times":{"type":"array","items":{"type":"string"},"description":"HH:MM по местному времени, до 4"},
					"weekdays":{"type":"array","items":{"type":"integer"},"description":"0=вс..6=сб; пусто — каждый день"}}}`),
			},
			run: runHelperCreate,
		},
		{
			def: claude.Tool{Name: "helper_list", Description: "Показать мини-помощников человека: цель, пауза/активен, серия дней, ссылка. " +
				"Покажи карточкой через show_options с действиями «Открыть»/«Пауза» или «Включить»/«Удалить» для каждого.",
				InputSchema: schema(`{"type":"object"}`)},
			run: runHelperList,
		},
		{
			def: claude.Tool{Name: "helper_pause", Description: "Поставить мини-помощника на паузу или снять с паузы (проактивные чек-ины останавливаются/возобновляются; журнал не трогается).",
				InputSchema: schema(`{"type":"object","required":["id","paused"],"properties":{"id":{"type":"string"},"paused":{"type":"boolean"}}}`)},
			run: runHelperPause,
		},
		{
			def: claude.Tool{Name: "helper_delete", Description: "Удалить мини-помощника и его журнал навсегда («удали трекер»).",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)},
			run: runHelperDelete,
		},
		{
			def: claude.Tool{
				Name: "helper_log",
				Description: "Записать в журнал мини-помощника то, что человек рассказал текстом (не фото — фото тарелки Ziz " +
					"обрабатывает сам при получении). done=true/false только для напарника по залу («сходил»/«пропустил»); для остальных не передавай.",
				InputSchema: schema(`{"type":"object","required":["id","text"],"properties":{
					"id":{"type":"string"}, "text":{"type":"string"}, "done":{"type":"boolean"}}}`),
			},
			run: runHelperLog,
		},
	}
}

func runHelperCreate(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.helperActions == nil {
		return nil, errNoHelpers
	}
	var p struct {
		Template                       string
		Name, Icon, Goal, Instructions string
		CheckinTimes                   []string `json:"checkin_times"`
		Weekdays                       []int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	var h helpers.Helper
	var url string
	var err error
	if t := strings.TrimSpace(p.Template); t != "" {
		h, url, err = a.helperActions.CreateFromTemplate(ctx, tc.handle, helpers.Kind(t))
	} else {
		h, url, err = a.helperActions.CreateCustom(ctx, tc.handle, p.Name, p.Icon, p.Goal, p.Instructions, p.CheckinTimes, p.Weekdays)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": h.ID, "name": h.Name, "icon": h.Icon, "url": url}, nil
}

func runHelperList(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if a.helperActions == nil {
		return nil, errNoHelpers
	}
	list := a.helperActions.List(tc.handle)
	out := make([]map[string]any, 0, len(list))
	now := a.now()
	for _, h := range list {
		out = append(out, map[string]any{
			"id": h.ID, "kind": h.Kind, "name": h.Name, "icon": h.Icon, "goal": h.Goal,
			"paused": h.Paused, "streak": helpers.Streak(h, now), "url": a.helperActions.URL(h.Slug),
		})
	}
	return out, nil
}

func runHelperPause(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.helperActions == nil {
		return nil, errNoHelpers
	}
	var p struct {
		ID     string
		Paused bool
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if err := a.helperActions.SetPaused(tc.handle, p.ID, p.Paused); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func runHelperDelete(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.helperActions == nil {
		return nil, errNoHelpers
	}
	var p struct{ ID string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if err := a.helperActions.Delete(tc.handle, p.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func runHelperLog(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.helperActions == nil {
		return nil, errNoHelpers
	}
	var p struct {
		ID, Text string
		Done     bool
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if helpers.ConcernSignal(p.Text) {
		return map[string]any{"logged": false, "concern": true,
			"note": "[internal note — do not quote, reply in the user's language] don't record numbers or suggest norms — respond to the person gently and offer support in your own words, without numbers"}, nil
	}
	e, err := a.helperActions.Log(tc.handle, p.ID, p.Text, p.Done)
	if err != nil {
		return nil, err
	}
	return map[string]any{"logged": true, "at": e.At.Format(time.DateOnly)}, nil
}
