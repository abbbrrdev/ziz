package app

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/browserbase"
)

// deliverBrowserbaseOutcome sends the result to the originating conversation.
// A handoff can contain private session information and goes to its owner.
func deliverBrowserbaseOutcome(ctx context.Context, o browserbase.Outcome, send func(context.Context, string, string) error) error {
	if o.AwaitingConfirm {
		if o.GroupID != "" {
			return send(ctx, o.GroupID, "Для продолжения отправил автору запроса подтверждение в личку.")
		}
		return nil
	}
	text := strings.TrimSpace(o.Text)
	if o.Blocked {
		text = "Для этого на сайте нужен вход в аккаунт или оплата — это делаешь только ты сам."
	}
	if o.Err != nil {
		text = "Не получилось открыть сайт. Попробуйте ещё раз или предложите другой вариант."
	}
	if text == "" {
		text = "Работа с сайтом завершена."
	}
	recipient := o.Owner
	if o.GroupID != "" {
		recipient = o.GroupID
	}
	if o.HandoffURL != "" {
		if o.GroupID != "" {
			if err := send(ctx, o.Owner, "Для задачи из группы нужно продолжить лично на сайте: "+o.HandoffURL); err != nil {
				return err
			}
			text += "\nДля продолжения отправил ссылку автору запроса в личку."
		} else {
			text += "\nПродолжи сам на сайте: " + o.HandoffURL
		}
	}
	return send(ctx, recipient, text)
}

func (a *app) sendBrowserbaseOutcome(ctx context.Context, r router, o browserbase.Outcome) {
	if o.Err != nil {
		a.log.Warn("browserbase task failed", "err", o.Err)
	}
	if a.orderOutcome(ctx, r, o) {
		return
	}
	if err := deliverBrowserbaseOutcome(ctx, o, r.Send); err != nil {
		a.log.Warn("browserbase result send", "err", err)
	}
}
