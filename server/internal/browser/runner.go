package browser

import (
	"context"
	"errors"

	"github.com/rauan/ziz/internal/desktop"
)

// Runner adapts the cloud browser session to the existing desktop computer-use
// loop. The model cycle stays in desktop.OpenAIRunner.
type Runner struct {
	Runner            desktop.Runner
	Session           *Session
	Progress          func(string)
	AllowIrreversible bool
}

func (r Runner) Run(ctx context.Context, instruction string) (string, error) {
	hands := protectedHands{session: r.Session, allowIrreversible: r.AllowIrreversible}
	if runner, ok := r.Runner.(*desktop.OpenAIRunner); ok {
		return runner.RunWithProgress(ctx, instruction, hands, desktop.Info{Name: "облачный браузер", OS: "linux"}, r.Progress)
	}
	return r.Runner.Run(ctx, instruction, hands, desktop.Info{Name: "облачный браузер", OS: "linux"})
}

type protectedHands struct {
	session           *Session
	allowIrreversible bool
}

func (h protectedHands) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
	if j.Kind == "step" {
		for _, a := range j.Actions {
			if a.Type == "screenshot" || a.Type == "wait" {
				continue
			}
			html, err := h.session.HTML(ctx)
			if err != nil {
				return desktop.Result{}, err
			}
			if reason := DetectHumanInput(html); reason != "" {
				return desktop.Result{}, errors.New(reason + "; передаю управление человеку")
			}
		}
	}
	j.AllowIrreversible = h.allowIrreversible
	return h.session.Do(ctx, j)
}

var _ desktop.Hands = (*Session)(nil)
