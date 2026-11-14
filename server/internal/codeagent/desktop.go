package codeagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ExecRequest is one CLI run on the person's computer.
type ExecRequest struct {
	Owner              string
	Device, DeviceName string
	Dir                string
	Agent              Agent
	Instruction        string
	Branch             string
}

// ExecOutcome is what the computer reports back after the CLI finishes.
type ExecOutcome struct {
	Diff   string // short diff summary (e.g. `git diff --stat`), shown to the person before any push
	Remote string // `git remote get-url origin`, used to find owner/repo for the PR
	// Blocked means the device itself refused to commit — e.g. a staged file
	// looked like a secret or was too large (internal/codeagent never sees
	// file contents; the device decides this, Reasons says why). Diff/Remote
	// are empty when Blocked is true: nothing was committed.
	Blocked bool
	Reasons []string
}

// Executor actually runs the CLI on the device — implemented in internal/app
// on top of internal/desktop's Hub (the real Mac/Windows app does the work);
// tests use a fake.
type Executor interface {
	Run(ctx context.Context, req ExecRequest) (ExecOutcome, error)
}

// Pusher pushes an already-reviewed branch and opens the PR, once the person
// said "да" to the diff.
type Pusher interface {
	Push(ctx context.Context, req ExecRequest, remote string) (prURL string, err error)
}

// DeviceCheck validates that owner may run tasks on device in dir: the
// device belongs to them (or they help its owner), it's online, and dir is
// in that device's whitelist («только папки из белого списка, который
// пользователь задал сам»). label is the device's name, for messages.
type DeviceCheck func(owner, device, dir string) (label string, online bool, err error)

// DesktopRunner runs a task's CLI on the person's own computer through
// internal/desktop, in its own branch, never pushing without confirmation.
type DesktopRunner struct {
	Store   *Store
	Allowed DeviceCheck
	Exec    Executor
	Push    Pusher
	// Timeout bounds one CLI run; default 20 minutes.
	Timeout time.Duration
	Now     func() time.Time

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func (r *DesktopRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *DesktopRunner) timeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return 20 * time.Minute
}

func branchName(a Agent) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "ziz/" + string(a) + "-" + hex.EncodeToString(b)
}

func (r *DesktopRunner) Start(ctx context.Context, t Task) (Result, error) {
	if strings.TrimSpace(t.Dir) == "" || strings.TrimSpace(t.Device) == "" {
		return Result{}, errors.New("нужны device и dir — на каком компьютере и в какой папке")
	}
	if strings.TrimSpace(t.Text) == "" {
		return Result{}, errors.New("нужен текст задачи")
	}
	if mention(t.Agent) == "" {
		return Result{}, fmt.Errorf("агент %q не поддерживается", t.Agent)
	}
	if t.Agent == Cursor {
		return Result{}, errors.New("Cursor запускаю только через GitHub (@cursor) — на твоём Mac у него нет песочницы")
	}
	if r.Allowed == nil || r.Exec == nil {
		return Result{}, errors.New("запуск агентов на компьютере не настроен")
	}
	label, online, err := r.Allowed(t.Owner, t.Device, t.Dir)
	if err != nil {
		return Result{}, err
	}
	if !online {
		return Result{}, fmt.Errorf("компьютер «%s» не в сети", label)
	}
	branch := branchName(t.Agent)
	row, err := r.Store.Create(Row{
		Owner: t.Owner, Mode: ModeDesktop, Agent: t.Agent, Task: t.Text, State: StateRunning,
		Device: t.Device, DeviceName: label, Dir: t.Dir, Branch: branch,
		Summary: fmt.Sprintf("запустил %s на «%s» в %s, ветка %s", t.Agent, label, t.Dir, branch),
	})
	if err != nil {
		return Result{}, err
	}
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.timeout())
	r.mu.Lock()
	if r.cancels == nil {
		r.cancels = map[string]context.CancelFunc{}
	}
	r.cancels[row.ID] = cancel
	r.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			r.mu.Lock()
			delete(r.cancels, row.ID)
			r.mu.Unlock()
		}()
		outcome, err := r.Exec.Run(runCtx, ExecRequest{Owner: t.Owner, Device: t.Device, DeviceName: label, Dir: t.Dir, Agent: t.Agent, Instruction: t.Text, Branch: branch})
		_, _ = r.Store.Update(t.Owner, row.ID, func(x *Row) error {
			if x.State.Terminal() {
				return nil // cancelled while running
			}
			switch {
			case err != nil:
				x.State, x.Error = StateFailed, err.Error()
			case outcome.Blocked:
				x.State, x.Summary = StateFailed, "не стал коммитить — похоже на секрет или большой файл: "+strings.Join(outcome.Reasons, "; ")
				x.Error = "заблокировано проверкой перед коммитом"
			case outcome.Diff == "":
				x.State, x.Summary = StateFailed, "агент не изменил ничего в репозитории"
				x.Error = "пустой diff"
			default:
				x.State, x.Diff, x.Remote = StateReady, outcome.Diff, outcome.Remote
				x.Summary = "готово: посмотри diff и скажи «запушь», чтобы открыть PR"
			}
			return nil
		})
	}()
	return row.Result(), nil
}

func (r *DesktopRunner) Status(ctx context.Context, owner, id string) (Result, error) {
	row, err := r.Store.Get(owner, id)
	if err != nil {
		return Result{}, err
	}
	return row.Result(), nil
}

func (r *DesktopRunner) Cancel(ctx context.Context, owner, id string) error {
	row, err := r.Store.Get(owner, id)
	if err != nil {
		return err
	}
	if row.State.Terminal() {
		return fmt.Errorf("задача уже в состоянии %q", row.State)
	}
	r.mu.Lock()
	cancel := r.cancels[id]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	_, err = r.Store.Update(owner, id, func(x *Row) error {
		x.State, x.Summary = StateCancelled, "остановлено по команде"
		return nil
	})
	return err
}

// ConfirmPush pushes the reviewed branch and opens the PR — only valid once
// the task is StateReady (diff already shown to the person).
func (r *DesktopRunner) ConfirmPush(ctx context.Context, owner, id string) (Result, error) {
	row, err := r.Store.Get(owner, id)
	if err != nil {
		return Result{}, err
	}
	if row.State != StateReady {
		return Result{}, fmt.Errorf("задача не готова к push (состояние %q)", row.State)
	}
	if !strings.HasPrefix(row.Branch, "ziz/") {
		return Result{}, fmt.Errorf("ветка %q не похожа на созданную Ziz — не пушу", row.Branch)
	}
	if r.Push == nil {
		return Result{}, errors.New("push на этом сервере не настроен")
	}
	prURL, err := r.Push.Push(ctx, ExecRequest{Owner: owner, Device: row.Device, DeviceName: row.DeviceName, Dir: row.Dir, Agent: row.Agent, Instruction: row.Task, Branch: row.Branch}, row.Remote)
	if err != nil {
		return Result{}, err
	}
	row, err = r.Store.Update(owner, id, func(x *Row) error {
		x.State, x.PRURL, x.Summary = StateDone, prURL, "запушил и открыл PR: "+prURL
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return row.Result(), nil
}
