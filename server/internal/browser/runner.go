package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/rauan/ziz/internal/desktop"
)

// Runner adapts the cloud browser session to the existing desktop computer-use
// loop. The model cycle stays in desktop.OpenAIRunner.
type Runner struct {
	Runner            desktop.Runner
	Session           *Session
	Progress          func(string)
	AllowIrreversible bool
	// LoginEmail is the address from the person's already connected mailbox.
	// protectedHands types it directly only into a visible email field on Site,
	// so the model never sees or relays the address.
	LoginEmail string
	Site       string
}

func (r Runner) Run(ctx context.Context, instruction string) (string, error) {
	hands := &protectedHands{session: r.Session, allowIrreversible: r.AllowIrreversible, loginEmail: strings.TrimSpace(r.LoginEmail), loginHost: loginHost(r.Site)}
	if hands.loginEmail != "" && hands.loginHost != "" {
		instruction += "\n\nЕсли на исходном сайте появится обычное поле e-mail для входа, браузер сам подставит уже подключённый адрес. Не вводи и не меняй его сам; продолжай только до пароля, CAPTCHA или одноразового кода."
	}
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
	loginEmail        string
	loginHost         string
	emailFilled       bool
}

func (h *protectedHands) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
	if j.Kind != "step" {
		return h.session.Do(ctx, j)
	}
	var last desktop.Result
	didAction := false
	for _, a := range j.Actions {
		if !h.emailFilled && h.loginEmail != "" && h.loginHost != "" {
			filled, err := h.session.FillKnownEmail(ctx, h.loginEmail, h.loginHost)
			if err != nil {
				return desktop.Result{}, err
			}
			if filled {
				h.emailFilled = true
			}
		}
		if h.emailFilled && a.Type == "type" && strings.EqualFold(strings.TrimSpace(a.Text), h.loginEmail) {
			continue // the field is already filled; never append the email twice
		}
		if a.Type != "screenshot" && a.Type != "wait" {
			html, err := h.session.HTML(ctx)
			if err != nil {
				return desktop.Result{}, err
			}
			// This error's text is diagnostic only (English, like
			// PaymentBlockedError/IrreversibleBlockedError in session.go) —
			// manager.go re-runs DetectHumanInput on the page itself right
			// after Run returns and sets Outcome.HandoffReason from that,
			// which is what cloudbrowser.go actually turns into a
			// translated, human-facing sentence.
			if reason := DetectHumanInput(html); reason != HandoffNone {
				return desktop.Result{}, fmt.Errorf("stopped: human input required (%s) — handing control to the person", reason)
			}
		}
		one := j
		one.Actions = []desktop.Action{a}
		one.AllowIrreversible = h.allowIrreversible
		var err error
		last, err = h.session.Do(ctx, one)
		if err != nil {
			return desktop.Result{}, err
		}
		didAction = true
	}
	if didAction {
		return last, nil
	}
	return h.session.Do(ctx, desktop.Job{Kind: "screenshot"})
}

func loginHost(site string) string {
	u, err := url.Parse(strings.TrimSpace(site))
	if err != nil {
		return ""
	}
	return u.Hostname()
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
