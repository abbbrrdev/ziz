package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/usage"
)

// Tools for long-running, multi-step dealings (see internal/task): a goal
// that outlives one message, a plan, what we're waiting on, and when to
// check again. Agent.Advance (below) is the engine that moves one forward
// when something happens — an outreach reply, a call ending, a scheduler tick.

var errNoTasks = errors.New("[internal note — do not quote, reply in the user's language] long-running tasks aren't set up on the server")

const maxActiveTasksInPrompt = 5

func taskTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "task_create",
				Description: "Завести долгое дело — когда нужно несколько шагов и/или дней: найти и забронировать, организовать, " +
					"следить за чем-то и купить, когда появится. Не для простых разовых действий (один звонок, один вопрос) — для них " +
					"обычные инструменты напрямую. После создания продолжай первые шаги в этом же сообщении (find_places, contact_business…), " +
					"передавая им task_id из ответа — тогда они сами привяжутся к делу.",
				InputSchema: schema(`{"type":"object","required":["goal"],"properties":{
					"goal":{"type":"string","description":"цель одним предложением, например «найти барбера на субботу и записать»"},
					"deadline":{"type":"string","description":"YYYY-MM-DD HH:MM, если есть срок"},
					"plan":{"type":"array","items":{"type":"string"},"description":"первые шаги, если уже понятны"}}}`),
			},
			run: runTaskCreate,
		},
		{
			def: claude.Tool{
				Name: "task_update",
				Description: "Обновить дело: план, статус, чего ждём, когда проверить снова, заметка о случившемся. Вызывай после каждого " +
					"значимого шага (ответ заведения, звонок завершён, человек что-то решил) — особенно внутри продолжения дела (событие «[Дело #…]»).",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{
					"id":{"type":"string"},
					"status":{"type":"string","enum":["active","waiting_user","waiting_external","done","failed","cancelled"]},
					"plan":{"type":"array","items":{"type":"object","required":["text"],"properties":{
						"text":{"type":"string"},"done":{"type":"boolean"}}},"description":"заменяет план целиком, если передан"},
					"note":{"type":"string","description":"короткая заметка о случившемся — добавляется к истории дела"},
					"waiting":{"type":"string","description":"чего конкретно ждём («ответ заведения», «решение человека»); оставь пустым, если не меняется"},
					"next_check":{"type":"string","description":"YYYY-MM-DD HH:MM — когда Ziz сам проверит дело снова; пусто — не менять"},
					"deadline":{"type":"string","description":"YYYY-MM-DD HH:MM; пусто — не менять"}}}`),
			},
			run: runTaskUpdate,
		},
		{
			def: claude.Tool{
				Name:        "task_list",
				Description: "Список дел человека (активные и завершённые), коротко. Для подробностей одного дела — task_get.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.tasks == nil {
					return nil, errNoTasks
				}
				return a.tasks.List(tc.handle), nil
			},
		},
		{
			def: claude.Tool{
				Name:        "task_get",
				Description: "Полные данные одного дела: план, заметки, ссылки на переписки и звонки.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				return ownedTask(a, tc.handle, p.ID)
			},
		},
		{
			def: claude.Tool{
				Name:        "task_cancel",
				Description: "Отменить дело по просьбе человека. Вежливо закрывает связанные переписки с заведениями (declined/cancelled там не ставит — cancelled).",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"note":{"type":"string"}}}`),
			},
			run: runTaskCancel,
		},
		{
			def: claude.Tool{
				Name:        "task_done",
				Description: "Отметить дело выполненным с итогом.",
				InputSchema: schema(`{"type":"object","required":["id","summary"],"properties":{"id":{"type":"string"},"summary":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID, Summary string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if _, err := ownedTask(a, tc.handle, p.ID); err != nil {
					return nil, err
				}
				t, err := a.tasks.Done(p.ID, p.Summary)
				if err != nil {
					return nil, err
				}
				return map[string]any{"done": t.ID}, nil
			},
		},
		{
			def: claude.Tool{
				Name: "track_followup",
				Description: "Тихо запомнить намерение без конкретного действия прямо сейчас («надо записаться к стоматологу», " +
					"«на выходных хочу в кино», «напомни потом ответить Аскару») и вернуться к нему самому в подходящий момент. " +
					"НЕ сообщай человеку, что завёл напоминание себе — просто продолжай разговор как обычно; Ziz сам заговорит об этом позже.",
				InputSchema: schema(`{"type":"object","required":["what","check_at"],"properties":{
					"what":{"type":"string","description":"что проверить/вспомнить, короткой фразой"},
					"why":{"type":"string","description":"контекст из разговора — поможет тебе самому вспомнить, зачем это"},
					"check_at":{"type":"string","description":"когда вернуться к этому в следующий раз: YYYY-MM-DD HH:MM по местному времени"},
					"max_attempts":{"type":"integer","description":"сколько раз пробовать, если в прошлый раз решишь промолчать; по умолчанию 2"}}}`),
			},
			run: runTrackFollowup,
		},
		{
			def: claude.Tool{
				Name:        "list_followups",
				Description: "Список того, что ты тихо держишь в уме для этого человека (track_followup) — для собственной памяти, не для пересказа человеку.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.tasks == nil {
					return nil, errNoTasks
				}
				return a.tasks.ListFollowups(tc.handle), nil
			},
		},
		{
			def: claude.Tool{
				Name:        "close_followup",
				Description: "Закрыть напоминание себе: done — уже сказал человеку или сделал, dropped — больше не актуально.",
				InputSchema: schema(`{"type":"object","required":["id","status"],"properties":{
					"id":{"type":"string"},"status":{"type":"string","enum":["done","dropped"]}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID, Status string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if _, err := ownedTask(a, tc.handle, p.ID); err != nil {
					return nil, err
				}
				var t task.Task
				var err error
				if p.Status == "done" {
					t, err = a.tasks.Done(p.ID, "")
				} else {
					t, err = a.tasks.Cancel(p.ID, "")
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"closed": t.ID, "status": t.Status}, nil
			},
		},
		{
			def: claude.Tool{
				Name: "set_proactive",
				Description: "Включить/выключить, можешь ли ты сам писать первым (напоминания, чек-ины, напоминания себе). " +
					"Вызывай по явной просьбе: «не пиши мне первым» → off, «можешь писать» → on.",
				InputSchema: schema(`{"type":"object","required":["on"],"properties":{"on":{"type":"boolean"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ On bool }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if err := a.store.SetProactive(tc.handle, p.On); err != nil {
					return nil, err
				}
				if p.On {
					return "[internal note — do not quote, reply in the user's language] now I can write first", nil
				}
				return "[internal note — do not quote, reply in the user's language] I won't write first anymore", nil
			},
		},
	}
}

// ownedTask fetches a task and checks it belongs to handle, folding "not
// found" and "not yours" into the same error so a tool can't be used to
// probe for other people's task ids.
func ownedTask(a *Agent, handle, id string) (task.Task, error) {
	if a.tasks == nil {
		return task.Task{}, errNoTasks
	}
	t, err := a.tasks.Get(id)
	if err != nil || t.Owner != handle {
		return task.Task{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] task %s not found", id)
	}
	return t, nil
}

func runTaskCreate(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Goal, Deadline string
		Plan           []string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.tasks == nil {
		return nil, errNoTasks
	}
	if strings.TrimSpace(p.Goal) == "" {
		return nil, errors.New("goal is empty")
	}
	var deadline time.Time
	if p.Deadline != "" {
		var err error
		if deadline, err = time.ParseInLocation("2006-01-02 15:04", p.Deadline, a.loc); err != nil {
			return nil, fmt.Errorf("deadline must be YYYY-MM-DD HH:MM: %w", err)
		}
	}
	var steps []task.Step
	for _, s := range p.Plan {
		if s = strings.TrimSpace(s); s != "" {
			steps = append(steps, task.Step{Text: s})
		}
	}
	t, err := a.tasks.Create(tc.handle, strings.TrimSpace(p.Goal), steps, deadline)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": t.ID, "task": t,
		"note": "[internal note — do not quote, reply in the user's language] continue with the first steps in this same message, pass task_id=" + t.ID + " to them so they link to the task"}, nil
}

const defaultFollowupMaxAttempts = 2

func runTrackFollowup(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		What, Why   string
		CheckAt     string `json:"check_at"`
		MaxAttempts int    `json:"max_attempts"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.tasks == nil {
		return nil, errNoTasks
	}
	if strings.TrimSpace(p.What) == "" {
		return nil, errors.New("what is empty")
	}
	checkAt, err := time.ParseInLocation("2006-01-02 15:04", p.CheckAt, a.loc)
	if err != nil {
		return nil, fmt.Errorf("check_at must be YYYY-MM-DD HH:MM: %w", err)
	}
	f, err := a.tasks.CreateFollowup(tc.handle, strings.TrimSpace(p.What), strings.TrimSpace(p.Why), checkAt,
		cmp.Or(p.MaxAttempts, defaultFollowupMaxAttempts))
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": f.ID}, nil
}

func runTaskUpdate(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		ID        string
		Status    string
		Plan      []task.Step
		Note      string
		Waiting   string
		NextCheck string `json:"next_check"`
		Deadline  string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if _, err := ownedTask(a, tc.handle, p.ID); err != nil {
		return nil, err
	}
	var nextCheck, deadline time.Time
	if p.NextCheck != "" {
		var err error
		if nextCheck, err = time.ParseInLocation("2006-01-02 15:04", p.NextCheck, a.loc); err != nil {
			return nil, fmt.Errorf("next_check must be YYYY-MM-DD HH:MM: %w", err)
		}
	}
	if p.Deadline != "" {
		var err error
		if deadline, err = time.ParseInLocation("2006-01-02 15:04", p.Deadline, a.loc); err != nil {
			return nil, fmt.Errorf("deadline must be YYYY-MM-DD HH:MM: %w", err)
		}
	}
	updated, err := a.tasks.Update(p.ID, func(t *task.Task) {
		if p.Status != "" {
			t.Status = p.Status
		}
		if len(p.Plan) > 0 {
			t.Plan = p.Plan
		}
		if p.Note != "" {
			t.Notes = append(t.Notes, task.Note{At: a.now(), Text: p.Note})
		}
		if p.Waiting != "" {
			t.Waiting = p.Waiting
		}
		if !nextCheck.IsZero() {
			t.NextCheck = nextCheck
		}
		if !deadline.IsZero() {
			t.Deadline = deadline
		}
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func runTaskCancel(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ ID, Note string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	t, err := ownedTask(a, tc.handle, p.ID)
	if err != nil {
		return nil, err
	}
	cancelled, err := a.tasks.Cancel(p.ID, p.Note)
	if err != nil {
		return nil, err
	}
	closedThreads, cancelledReminders := 0, 0
	for _, l := range t.Links {
		switch l.Kind {
		case task.LinkOutreach:
			if a.outreach != nil {
				if _, err := a.outreach.Close(tc.handle, l.Ref, "cancelled", "дело отменено"); err == nil {
					closedThreads++
				}
			}
		case task.LinkReminder:
			if ok, _ := a.store.CancelReminder(tc.handle, l.Ref); ok {
				cancelledReminders++
			}
		}
	}
	return map[string]any{"cancelled": cancelled.ID, "closed_threads": closedThreads, "cancelled_reminders": cancelledReminders}, nil
}

// tasksLine is the compact "active tasks" block in the system prompt: up to
// maxActiveTasksInPrompt, goal + status + what we're waiting on + next
// undone step. Full detail is a task_get call away.
func (a *Agent) tasksLine(handle string) string {
	if a.tasks == nil {
		return ""
	}
	active := a.tasks.Active(handle, maxActiveTasksInPrompt)
	if len(active) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nActive tasks:")
	for _, t := range active {
		step := "—"
		for _, s := range t.Plan {
			if !s.Done {
				step = s.Text
				break
			}
		}
		waiting := t.Waiting
		if waiting == "" {
			waiting = "nothing"
		}
		fmt.Fprintf(&b, "\n- #%s %s — status: %s; waiting on: %s; next step: %s", t.ID, t.Goal, t.Status, waiting, step)
	}
	b.WriteString("\nFull task detail — task_get.")
	return b.String()
}

// advanceNote builds Advance's internal system note — the "Wake" of
// docs/tasks/03-proactive.md for followups (Reas: decide whether to say
// something now, empty if not) and the usual "continue the deal" framing
// for everything else. One engine, two tones, by Task.Kind.
func advanceNote(t task.Task, event string) string {
	if t.IsFollowup() {
		return fmt.Sprintf("[Проверка: %s. Событие: %s. Реши, стоит ли сейчас написать человеку об этом — коротко, по-дружески, "+
			"как сам бы заговорил, а не формально. Если момент не подходящий или сказать нечего — не отвечай вообще; "+
			"если нужно перенести следующую проверку — task_update, тоже без ответа.]",
			t.Goal, event)
	}
	return fmt.Sprintf("[Дело #%s: %s. Событие: %s. Продолжи дело: обнови план и статус через task_update; "+
		"напиши мне, только если нужно моё решение или есть результат — иначе просто обнови дело и ничего не отвечай.]",
		t.ID, t.Goal, event)
}

// Advance moves one task forward in response to an event (an outreach
// reply, a call ending, a scheduler tick) — an internal run of the agent,
// not a message from the person. Unlike Handle, an empty model reply means
// nothing gets sent: most advances are "update the plan, keep waiting,"
// silently. Calls for the same task id are serialized (task.Locker), so two
// events can never advance the same task at once.
func (a *Agent) Advance(ctx context.Context, taskID, event string) (string, error) {
	if a.tasks == nil {
		return "", errNoTasks
	}
	unlock := a.taskLocks.Lock(taskID)
	defer unlock()

	t, err := a.tasks.Get(taskID)
	if err != nil {
		return "", err
	}
	if task.Terminal(t.Status) {
		return "", nil
	}

	ctx = usage.With(ctx, t.Owner, usage.FeatureChat)
	ctx = claude.WithTurn(ctx)
	now := a.now().In(a.loc)
	u := a.store.User(t.Owner, a.defaultCity)
	tc := toolCtx{handle: t.Owner, city: a.defaultCity, now: now, taskID: taskID}
	known, cityKnown := kino.CityByID(u.City)
	if cityKnown {
		tc.city = known.ID
	}
	def, _ := kino.CityByID(a.defaultCity)

	note := advanceNote(t, event)
	msgs := historyMessages(u.History)
	msgs = append(msgs, claude.UserText(note))
	system := a.buildSystemBlocks(t.Owner, u, now, known.Name, def.Name, a.outreach.Active(t.Owner), a.peopleLine(t.Owner)+a.computerLine(t.Owner)+a.tasksLine(t.Owner))

	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return "", err
	}
	reply = strings.TrimSpace(reply)
	a.log.Info("task advanced", "id", taskID, "event", event, "said_something", reply != "")
	if reply == "" {
		return "", nil
	}
	if err := a.store.AppendHistory(t.Owner, store.Turn{Role: "user", Text: note, At: now}, store.Turn{Role: "assistant", Text: reply, At: a.now()}); err != nil {
		a.log.Warn("save history", "err", err)
	}
	return reply, nil
}
