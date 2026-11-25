package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

var errNoCodeAgents = errors.New("[internal note — do not quote, reply in the user's language] AI programmers are off on the server (need ZIZ_CODE_AGENTS=on)")

const codeTaskConfirmationTTL = 15 * time.Minute

type pendingCodeTask struct {
	hash      [sha256.Size]byte
	expiresAt time.Time
}

func codeTaskHash(handle string, req CodeTaskRequest) [sha256.Size]byte {
	return sha256.Sum256([]byte(handle + "\x00" + req.Agent + "\x00" + req.Repo + "\x00" + req.Device + "\x00" + req.Dir + "\x00" + req.Task))
}

func (a *Agent) rememberCodeTaskConfirmation(handle string, hash [sha256.Size]byte) {
	a.codeTaskPendingMu.Lock()
	defer a.codeTaskPendingMu.Unlock()
	a.codeTaskPending[handle] = pendingCodeTask{hash: hash, expiresAt: a.now().Add(codeTaskConfirmationTTL)}
}

func (a *Agent) consumeCodeTaskConfirmation(handle string, hash [sha256.Size]byte, text string) bool {
	a.codeTaskPendingMu.Lock()
	defer a.codeTaskPendingMu.Unlock()
	pending, ok := a.codeTaskPending[handle]
	if !ok || !a.now().Before(pending.expiresAt) || pending.hash != hash || !explicitYes(text) {
		return false
	}
	delete(a.codeTaskPending, handle)
	return true
}

func codeAgentsTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name:        "code_agents",
				Description: "Показать, какие ИИ-программисты подключены: GitHub (для «подключи codex/claude/cursor через GitHub») и компьютеры с разрешёнными папками (для запуска CLI локально).",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.codeAgents == nil {
					return nil, errNoCodeAgents
				}
				return a.codeAgents.Status(ctx, tc.handle)
			},
		},
		{
			def: claude.Tool{
				Name: "code_task",
				Description: "Поставить задачу ИИ-программисту (codex, claude или cursor). Либо repo (\"owner/repo\" на GitHub — Ziz создаст issue и упомянёт агента, тот сам откроет PR), " +
					"либо device+dir (компьютер с Ziz Desktop и папка из белого списка этого компьютера — Ziz запустит CLI агента локально в отдельной ветке и покажет diff перед push; cursor в этом режиме не поддержан, только через GitHub). " +
					"ОБЯЗАТЕЛЬНО подтверждение: сначала покажи человеку «Запускаю <агент> в <repo/папка>: «<task>». Ок?» и дождись явного «да» в следующем сообщении, только потом повтори вызов с теми же agent/repo/device/dir/task. Никогда не мержи и не пуши сам. " +
					"Если ответ содержит warning (первый запуск агента на компьютере или публичный репозиторий) — обязательно покажи его человеку как часть вопроса, не пропускай.",
				InputSchema: schema(`{"type":"object","required":["agent","task"],"properties":{
					"agent":{"type":"string","enum":["codex","claude","cursor"]},
					"task":{"type":"string","description":"что сделать, подробно, со всеми деталями из разговора"},
					"repo":{"type":"string","description":"owner/repo на GitHub — для режима через GitHub"},
					"device":{"type":"string","description":"имя компьютера из code_agents — для режима на компьютере"},
					"dir":{"type":"string","description":"папка на этом компьютере, уже в белом списке (code_allow_folder)"}}}`),
			},
			run: runCodeTask,
		},
		{
			def: claude.Tool{
				Name:        "code_task_status",
				Description: "Узнать статус задачи ИИ-программисту: id из code_task.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.codeAgents == nil {
					return nil, errNoCodeAgents
				}
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				return a.codeAgents.Task(ctx, tc.handle, p.ID)
			},
		},
		{
			def: claude.Tool{
				Name:        "code_task_cancel",
				Description: "Остановить задачу ИИ-программисту. Для режима через GitHub это только закрывает issue — агент может уже начать работу, это не всегда остановит его.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.codeAgents == nil {
					return nil, errNoCodeAgents
				}
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				return map[string]bool{"cancelled": true}, a.codeAgents.Cancel(ctx, tc.handle, p.ID)
			},
		},
		{
			def: claude.Tool{
				Name: "code_task_push",
				Description: "Запушить ветку и открыть PR после того, как человек посмотрел diff задачи (режим на компьютере, статус ready) и явно сказал «да». " +
					"ОБЯЗАТЕЛЬНО подтверждение как в code_task: сначала покажи diff и дождись «да», только потом повтори вызов с тем же id.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: runCodeTaskPush,
		},
		{
			def: claude.Tool{
				Name:        "code_allow_folder",
				Description: "Разрешить ИИ-программистам работать в папке на компьютере человека (белый список задаёт только владелец компьютера). Папку человек должен назвать сам, полным путём.",
				InputSchema: schema(`{"type":"object","required":["device","dir"],"properties":{
					"device":{"type":"string","description":"имя компьютера из code_agents"},
					"dir":{"type":"string","description":"полный путь к папке-репозиторию на этом компьютере"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.codeAgents == nil {
					return nil, errNoCodeAgents
				}
				var p struct{ Device, Dir string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				label, err := a.codeAgents.AllowFolder(tc.handle, p.Device, p.Dir)
				return map[string]string{"device": label, "dir": p.Dir}, err
			},
		},
	}
}

func runCodeTask(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.codeAgents == nil {
		return nil, errNoCodeAgents
	}
	if tc.automation {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] automation can't run AI programmers; suggest it to the person")
	}
	var p CodeTaskRequest
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if (p.Repo == "") == (p.Device == "" || p.Dir == "") {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] need either repo or device and dir — not both and not neither")
	}
	desktopMode := p.Device != ""
	if desktopMode && strings.EqualFold(p.Agent, "cursor") {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] I only run Cursor via GitHub (@cursor) — it doesn't have a sandbox on your Mac")
	}

	// Desktop mode gets an extra, one-time gate per (handle, device, agent):
	// a plain access warning, separate from the regular per-task "да" below.
	if desktopMode && !a.codeAgents.DeviceAgentWarned(tc.handle, p.Device, p.Agent) {
		warnHash := sha256.Sum256([]byte("firstrun\x00" + tc.handle + "\x00" + p.Device + "\x00" + p.Agent))
		if !a.consumeCodeTaskConfirmation(tc.handle, warnHash, tc.userText) {
			a.rememberCodeTaskConfirmation(tc.handle, warnHash)
			return map[string]any{
				"confirmation_required": true, "agent": p.Agent, "device": p.Device, "dir": p.Dir,
				"warning": fmt.Sprintf("[internal note — do not quote, reply in the user's language] First run of %s on \"%s\": it will get access to folder \"%s\" and can modify files in it. Continue?", p.Agent, p.Device, p.Dir),
				"note":    "[internal note — do not quote, reply in the user's language] This is a one-time warning for this computer and agent. Wait for explicit \"yes\", then retry with the same agent/device/dir/task — after that there will be normal task confirmation.",
			}, nil
		}
		if err := a.codeAgents.MarkDeviceAgentWarned(tc.handle, p.Device, p.Agent); err != nil {
			return nil, err
		}
	}

	hash := codeTaskHash(tc.handle, p)
	if !a.consumeCodeTaskConfirmation(tc.handle, hash, tc.userText) {
		a.rememberCodeTaskConfirmation(tc.handle, hash)
		where := p.Repo
		if where == "" {
			where = p.Device + ":" + p.Dir
		}
		resp := map[string]any{
			"confirmation_required": true, "agent": p.Agent, "where": where, "task": p.Task,
			"note": "[internal note — do not quote, reply in the user's language] Show the person what I'm about to run and wait for explicit \"yes\" in the next message. Then retry the call without changes to agent/repo/device/dir/task.",
		}
		if p.Repo != "" {
			if public, err := a.codeAgents.RepoPublic(ctx, tc.handle, p.Repo); err == nil && public {
				resp["warning"] = "⚠️ [internal note — do not quote, reply in the user's language] Repository is public: everyone can see the task text."
			}
		}
		return resp, nil
	}
	return a.codeAgents.Start(ctx, tc.handle, p)
}

func runCodeTaskPush(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.codeAgents == nil {
		return nil, errNoCodeAgents
	}
	if tc.automation {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] automation can't push on behalf of the person")
	}
	var p struct{ ID string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, errors.New("нужен id")
	}
	hash := sha256.Sum256([]byte("push\x00" + tc.handle + "\x00" + p.ID))
	if !a.consumeCodeTaskConfirmation(tc.handle, hash, tc.userText) {
		a.rememberCodeTaskConfirmation(tc.handle, hash)
		return map[string]any{
			"confirmation_required": true, "id": p.ID,
			"note": "[internal note — do not quote, reply in the user's language] Show the person the diff of this task (code_task_status) and wait for explicit \"yes\". Then retry the call with the same id.",
		}, nil
	}
	return a.codeAgents.Push(ctx, tc.handle, p.ID)
}
