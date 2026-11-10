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
	hands := &protectedHands{session: r.Session, allowIrreversible: r.AllowIrreversible}
	if runner, ok := r.Runner.(*desktop.OpenAIRunner); ok {
		text, err := runner.RunWithProgress(ctx, instruction, hands, desktop.Info{Name: "облачный браузер", OS: "linux"}, r.Progress)
		if hands.paymentBlocked != nil {
			return text, hands.paymentBlocked
		}
		return text, err
	}
	text, err := r.Runner.Run(ctx, instruction, hands, desktop.Info{Name: "облачный браузер", OS: "linux"})
	if hands.paymentBlocked != nil {
		return text, hands.paymentBlocked
	}
	return text, err
}

type protectedHands struct {
	session           *Session
	allowIrreversible bool
	paymentBlocked    *PaymentBlockedError
}

func (h *protectedHands) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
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

// OpenURL, GoBack and Reload are exposed only through desktop.Navigator. The
// regular Mac/Windows Hands deliberately do not implement that interface.
func (h *protectedHands) OpenURL(ctx context.Context, target string) error {
	err := h.session.OpenURL(ctx, target)
	h.rememberPayment(err)
	return err
}

func (h *protectedHands) GoBack(ctx context.Context) error {
	err := h.session.GoBack(ctx)
	h.rememberPayment(err)
	return err
}

func (h *protectedHands) Reload(ctx context.Context) error {
	err := h.session.Reload(ctx)
	h.rememberPayment(err)
	return err
}

func (h *protectedHands) rememberPayment(err error) {
	var blocked *PaymentBlockedError
	if errors.As(err, &blocked) {
		h.paymentBlocked = blocked
	}
}

var _ desktop.Hands = (*Session)(nil)
var _ desktop.Navigator = (*protectedHands)(nil)
