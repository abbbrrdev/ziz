package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/codeagent"
	"github.com/rauan/ziz/internal/desktop"
)

const codeAgentsPollInterval = 2 * time.Minute

// startCodeAgents finishes wiring задача 28 (internal/codeagent): the
// desktop-mode runner needs internal/desktop's Hub, which startDesktop just
// above builds, so this has to run after it; and the GitHub-mode poll loop
// («опрос с паузой» — there is no webhook here) needs the dispatcher to
// actually tell the person in chat.
func (a *app) startCodeAgents(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.codeGitHub != nil {
		a.codeGitHub.Notify = func(row codeagent.Row) { d.dispatchSystem(row.Owner, row.Owner, codeTaskNote(row)) }
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(codeAgentsPollInterval)
			defer t.Stop()
			for {
				a.codeGitHub.Poll(ctx)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	if a.desktop != nil && a.devices != nil && a.codeTasks != nil {
		a.codeDesktop = &codeagent.DesktopRunner{
			Store:   a.codeTasks,
			Allowed: a.codeDeviceCheck,
			Exec:    desktopExecutor{a.desktop},
			Push:    desktopPusher{a.desktop, a.codeGitHub},
		}
	}
}

func codeTaskNote(row codeagent.Row) string {
	return fmt.Sprintf("[Отчёт ИИ-программиста (%s), задача «%s»: %s. Перескажи человеку коротко по-русски.]", row.Agent, row.Task, row.Summary)
}

// codeDeviceCheck is codeagent.DeviceCheck: only a device's own owner (never
// a helper) may hand it coding tasks, only in a folder they whitelisted.
func (a *app) codeDeviceCheck(owner, device, dir string) (string, bool, error) {
	if a.devices == nil {
		return "", false, errors.New("Ziz Desktop не настроен")
	}
	for _, dv := range a.devices.For(owner) {
		if !strings.EqualFold(dv.Name, device) && dv.ID != device {
			continue
		}
		if dv.Owner != owner {
			return dv.Name, false, errors.New("папки на компьютере может разрешать и использовать только его владелец")
		}
		if !dv.RepoAllowed(dir) {
			return dv.Name, false, fmt.Errorf("папка «%s» не в белом списке «%s» — сначала code_allow_folder", dir, dv.Name)
		}
		return dv.Name, a.desktop.Status(dv).Online, nil
	}
	return "", false, fmt.Errorf("компьютера «%s» нет в твоём списке", device)
}

// desktopExecutor is codeagent.Executor: it ships one CLI run to the device
// through internal/desktop's existing job/poll mechanism.
type desktopExecutor struct{ hub *desktop.Hub }

func (e desktopExecutor) Run(ctx context.Context, req codeagent.ExecRequest) (codeagent.ExecOutcome, error) {
	res, err := e.hub.RunCode(ctx, desktop.Device{ID: req.Device}, desktop.Job{
		Kind: "exec", Dir: req.Dir, Agent: string(req.Agent), Branch: req.Branch, Text: req.Instruction,
	}, 20*time.Minute)
	if err != nil {
		return codeagent.ExecOutcome{}, err
	}
	return codeagent.ExecOutcome{Diff: res.Diff, Remote: res.Remote, Blocked: res.Blocked, Reasons: res.Reasons}, nil
}

// desktopPusher is codeagent.Pusher: it asks the device to push the already
// reviewed branch, then opens the PR with the owner's own GitHub token
// (reusing GitHubRunner.Token — no separate credential for this).
type desktopPusher struct {
	hub *desktop.Hub
	gh  *codeagent.GitHubRunner
}

func (p desktopPusher) Push(ctx context.Context, req codeagent.ExecRequest, remote string) (string, error) {
	if !strings.HasPrefix(req.Branch, "ziz/") {
		return "", fmt.Errorf("ветка %q не похожа на созданную Ziz — не пушу", req.Branch)
	}
	if _, err := p.hub.RunCode(ctx, desktop.Device{ID: req.Device}, desktop.Job{
		Kind: "push", Dir: req.Dir, Branch: req.Branch,
	}, 5*time.Minute); err != nil {
		return "", err
	}
	repo, err := codeagent.ParseGitHubRemote(remote)
	if err != nil {
		return "", err // pushed, but can't even link a PR without a GitHub remote
	}
	compare := fmt.Sprintf("https://github.com/%s/compare/%s?expand=1", repo, req.Branch)
	if p.gh == nil || p.gh.Token == nil {
		return compare, nil // no GitHub connector: a plain compare link still works
	}
	token, err := p.gh.Token(ctx, req.Owner)
	if err != nil {
		return compare, nil
	}
	title := req.Instruction
	if rs := []rune(title); len(rs) > 70 {
		title = string(rs[:70]) + "…"
	}
	prURL, err := codeagent.OpenPR(ctx, nil, "", token, repo, req.Branch, title, "— задача от Ziz ("+string(req.Agent)+")")
	if err != nil {
		return compare, nil // pushed fine; opening the PR via API failed, fall back to the link
	}
	return prURL, nil
}

// codeAgentsAdapter implements agent.CodeAgents on top of codeGitHub /
// codeDesktop — the same shape as the `computers` adapter in desktop.go.
type codeAgentsAdapter struct{ a *app }

func (c codeAgentsAdapter) Status(ctx context.Context, handle string) (agent.CodeAgentsStatus, error) {
	var st agent.CodeAgentsStatus
	if c.a.connectors != nil {
		if _, err := c.a.connectors.Get(handle, "github"); err == nil {
			st.GitHub = true
		}
	}
	if c.a.devices != nil {
		for _, dv := range c.a.devices.For(handle) {
			if dv.Owner == handle {
				st.Devices = append(st.Devices, agent.CodeDevice{Name: dv.Name, Repos: dv.Repos})
			}
		}
	}
	return st, nil
}

func (c codeAgentsAdapter) Start(ctx context.Context, handle string, req agent.CodeTaskRequest) (agent.CodeTaskInfo, error) {
	ag, err := codeagent.ParseAgent(req.Agent)
	if err != nil {
		return agent.CodeTaskInfo{}, err
	}
	t := codeagent.Task{Owner: handle, Agent: ag, Text: req.Task, Repo: req.Repo, Device: req.Device, Dir: req.Dir}
	if req.Repo != "" {
		if c.a.codeGitHub == nil {
			return agent.CodeTaskInfo{}, errors.New("[internal note — do not quote, reply in the user's language] GitHub mode not configured (requires ZIZ_SECRET_KEY and ZIZ_PUBLIC_URL)")
		}
		res, err := c.a.codeGitHub.Start(ctx, t)
		return codeTaskInfo(res), err
	}
	if c.a.codeDesktop == nil {
		return agent.CodeTaskInfo{}, errors.New("[internal note — do not quote, reply in the user's language] running on computer not configured (requires Ziz Desktop)")
	}
	res, err := c.a.codeDesktop.Start(ctx, t)
	return codeTaskInfo(res), err
}

func (c codeAgentsAdapter) runnerFor(handle, id string) (codeagent.Runner, codeagent.Row, error) {
	if c.a.codeTasks == nil {
		return nil, codeagent.Row{}, errors.New("[internal note — do not quote, reply in the user's language] AI programmers are off")
	}
	row, err := c.a.codeTasks.Get(handle, id)
	if err != nil {
		return nil, codeagent.Row{}, err
	}
	if row.Mode == codeagent.ModeGitHub {
		return c.a.codeGitHub, row, nil
	}
	return c.a.codeDesktop, row, nil
}

func (c codeAgentsAdapter) Task(ctx context.Context, handle, id string) (agent.CodeTaskInfo, error) {
	r, row, err := c.runnerFor(handle, id)
	if err != nil {
		return agent.CodeTaskInfo{}, err
	}
	if r == nil {
		return agent.CodeTaskInfo{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] mode %q is not configured right now", row.Mode)
	}
	res, err := r.Status(ctx, handle, id)
	return codeTaskInfo(res), err
}

func (c codeAgentsAdapter) Cancel(ctx context.Context, handle, id string) error {
	r, row, err := c.runnerFor(handle, id)
	if err != nil {
		return err
	}
	if r == nil {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] mode %q is not configured right now", row.Mode)
	}
	return r.Cancel(ctx, handle, id)
}

func (c codeAgentsAdapter) Push(ctx context.Context, handle, id string) (agent.CodeTaskInfo, error) {
	if c.a.codeDesktop == nil {
		return agent.CodeTaskInfo{}, errors.New("[internal note — do not quote, reply in the user's language] running on computer not configured")
	}
	res, err := c.a.codeDesktop.ConfirmPush(ctx, handle, id)
	return codeTaskInfo(res), err
}

func (c codeAgentsAdapter) AllowFolder(handle, device, dir string) (string, error) {
	if c.a.devices == nil {
		return "", errors.New("[internal note — do not quote, reply in the user's language] Ziz Desktop not configured")
	}
	dv, err := c.a.devices.AllowRepo(handle, device, dir)
	return dv.Name, err
}

func (c codeAgentsAdapter) DeviceAgentWarned(handle, device, agentName string) bool {
	if c.a.codeTasks == nil {
		return false
	}
	return c.a.codeTasks.Warned(handle, device, codeagent.Agent(strings.ToLower(agentName)))
}

func (c codeAgentsAdapter) MarkDeviceAgentWarned(handle, device, agentName string) error {
	if c.a.codeTasks == nil {
		return errors.New("[internal note — do not quote, reply in the user's language] AI programmers are off")
	}
	return c.a.codeTasks.MarkWarned(handle, device, codeagent.Agent(strings.ToLower(agentName)))
}

func (c codeAgentsAdapter) RepoPublic(ctx context.Context, handle, repo string) (bool, error) {
	if c.a.codeGitHub == nil {
		return false, errors.New("[internal note — do not quote, reply in the user's language] GitHub mode not configured")
	}
	return c.a.codeGitHub.RepoPublic(ctx, handle, repo)
}

func codeTaskInfo(r codeagent.Result) agent.CodeTaskInfo {
	return agent.CodeTaskInfo{
		ID: r.ID, Mode: string(r.Mode), Agent: string(r.Agent), State: string(r.State),
		PRURL: r.PRURL, Branch: r.Branch, Diff: r.Diff, Summary: r.Summary, Error: r.Error,
	}
}
