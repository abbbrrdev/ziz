package platonus

import (
	"context"
	"errors"
	"fmt"

	"github.com/rauan/ziz/internal/browser"
)

// ErrWrongCredentials means the submit went through but the resulting page
// is still a login form — almost always a wrong email/password, occasionally
// a CAPTCHA or two-factor step Ziz cannot pass (those need a human).
var ErrWrongCredentials = errors.New("не получилось войти — проверь ссылку, email и пароль от Platonus")

// Login opens url in sess and submits email+password through the visible
// login form. A nil return means the resulting page no longer shows a
// password field — the best signal available without knowing this
// particular university's markup (see package doc).
func Login(ctx context.Context, sess *browser.Session, url, email, password string) error {
	if err := sess.Navigate(ctx, url); err != nil {
		return fmt.Errorf("platonus: open %s: %w", url, err)
	}
	ok, err := sess.SubmitLoginForm(ctx, email, password)
	if err != nil {
		return fmt.Errorf("platonus: submit login form: %w", err)
	}
	if !ok {
		return errors.New("на странице не нашлись поля логина и пароля — проверь ссылку")
	}
	loggedIn, err := sess.LoggedIn(ctx)
	if err != nil {
		return fmt.Errorf("platonus: check login result: %w", err)
	}
	if !loggedIn {
		return ErrWrongCredentials
	}
	return nil
}
