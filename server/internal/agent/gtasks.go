package agent

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/gtasks"
)

// Tools for Google Tasks (see internal/google for the OAuth side,
// internal/gtasks for the REST client): connecting, listing open tasks,
// adding one and marking one done.

var gtasksScopes = []string{google.ScopeTasks}

var errNoGTasks = errors.New("[internal note — do not quote, reply in the user's language] Google Tasks are disabled (requires ZIZ_GTASKS=on)")

// SetGTasks makes the Tasks tools available only when the explicit feature
// flag is on.
func (a *Agent) SetGTasks(c *gtasks.Client) {
	a.gtasks = c
	if a.gtasksToolsRegistered {
		return
	}
	for _, t := range gtasksTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.gtasksToolsRegistered = true
}

func gtasksTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "connect_tasks",
				Description: "Подключить Google Задачи. Возвращает ссылку connect_url — передай её человеку ТОЧНО как в результате " +
					"инструмента, не меняя ни одного символа. already_connected=true — уже подключено, новую ссылку не присылай.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.google == nil || a.gtasks == nil {
					return nil, errNoGTasks
				}
				if a.google.Connected(tc.handle) && a.google.HasScopes(tc.handle, gtasksScopes) {
					return map[string]any{"already_connected": true}, nil
				}
				url, err := a.google.Connect(tc.handle, gtasksScopes)
				if err != nil {
					return nil, err
				}
				return map[string]any{"connect_url": url}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "tasks_list",
				Description: "Список открытых задач человека в Google Задачах (без выполненных), срок раньше — первым.",
				InputSchema: schema(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":50,"description":"по умолчанию 20"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Limit int }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.gtasksToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				tasks, err := a.gtasks.List(ctx, token, p.Limit)
				if err != nil {
					return nil, err
				}
				return map[string]any{"tasks": tasks}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "tasks_add",
				Description: "Добавить задачу в Google Задачи.",
				InputSchema: schema(`{"type":"object","required":["title"],"properties":{
					"title":{"type":"string"},
					"due":{"type":"string","description":"YYYY-MM-DD, если есть срок"},
					"notes":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Title, Due, Notes string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.gtasksToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				var due *time.Time
				if p.Due != "" {
					d, err := time.ParseInLocation(time.DateOnly, p.Due, a.loc)
					if err != nil {
						return nil, errors.New("due must be YYYY-MM-DD")
					}
					due = &d
				}
				task, err := a.gtasks.Add(ctx, token, p.Title, p.Notes, due)
				if err != nil {
					return nil, err
				}
				return map[string]any{"created": task}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "tasks_done",
				Description: "Отметить задачу выполненной. id — из tasks_list.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.gtasksToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				task, err := a.gtasks.Complete(ctx, token, p.ID)
				if err != nil {
					return nil, err
				}
				return map[string]any{"done": task}, nil
			},
		},
	}
}

// gtasksToken resolves handle's Tasks access token, with clear errors for
// the two reasons a tool can't proceed: Tasks isn't configured at all, or
// this person hasn't connected it yet.
func (a *Agent) gtasksToken(ctx context.Context, handle string) (string, error) {
	if a.google == nil || a.gtasks == nil {
		return "", errNoGTasks
	}
	if !a.google.HasScopes(handle, gtasksScopes) {
		return "", errors.New("[internal note — do not quote, reply in the user's language] tasks not connected — suggest connect_tasks")
	}
	return a.google.Token(ctx, handle)
}
