package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/rich"
)

// confirmManager implements agent.ConfirmGate (docs/security-audit-2026-11.md
// finding #9): Propose is the only place a pending-gated tool call's
// arguments turn into a confirmation card. The card's entire visible text
// is summary — built by the tool's own code in internal/agent from those
// arguments, never from anything the model might say afterward. The actual
// execution only ever happens in resolveAction below, strictly after a
// verified tap/word reply resolves that exact card.
type confirmManager struct {
	a    *app
	rich *richManager
}

func newConfirmManager(a *app, rm *richManager) *confirmManager {
	return &confirmManager{a: a, rich: rm}
}

func (c *confirmManager) Propose(ctx context.Context, owner string, msg *group.Message, kind, summary, taskID string, args json.RawMessage) error {
	act, superseded, err := c.a.pending.Create(owner, kind, taskID, args, summary)
	if err != nil {
		return err
	}
	// Rule: changing the arguments (a new business, a new time, a new
	// text) burns the old card instead of letting it still resolve to the
	// old arguments — pending.Create already marked the old record
	// superseded; this disables its actual card too, so a stale tap on it
	// reports expired rather than silently doing nothing.
	for _, batchID := range superseded {
		if err := c.a.actions.Cancel(batchID); err != nil {
			c.a.log.Warn("pending: cancel superseded card", "batch", batchID, "err", err)
		}
	}
	items := []rich.Option{{Title: "Да"}, {Title: "Нет"}}
	if kind == "photo_action" || kind == "meetup_booking" {
		user := owner
		if msg != nil {
			user = msg.Author.ID
		}
		lang := c.a.userLang(user)
		items = []rich.Option{{Title: i18n.T(lang, "photo_action.yes"), Choice: "да"}, {Title: i18n.T(lang, "photo_action.no"), Choice: "нет"}}
	}
	batch, err := c.rich.showOptions(ctx, owner, msg, rich.Options{Title: summary, Ephemeral: kind == "photo_action", Items: items}, "button_confirm")
	if err != nil {
		_, _ = c.a.pending.Resolve(act.ID, owner, false)
		return err
	}
	if batch.ID == "" {
		return errors.New("[internal note — do not quote, reply in the user's language] couldn't show the confirmation card")
	}
	return c.a.pending.BindBatch(act.ID, batch.ID)
}

// resolveAction is what every confirmation-resolution call site (a
// Telegram button/widget tap, a native poll vote, a numbered or да/нет
// text reply, a mobile tap) must call instead of resolvedMessage directly:
// it checks whether the resolved action's batch belongs to a pending
// external action and, if so, executes or cancels it right here —
// synchronously, before the model ever sees anything — instead of
// re-entering the model with a bare "[Нажал «Да»…] да" and trusting it to
// redo the real work. Any other resolved action (an ordinary
// show_options/ask_choice pick) falls back to resolvedMessage exactly as
// before.
func (a *app) resolveAction(ctx context.Context, act action.Action) string {
	if text, handled := a.orderHandoffAction(ctx, act); handled {
		return text
	}
	if a.orderFlow != nil {
		if text, handled := a.orderFlow.orderAction(ctx, act); handled {
			return text
		}
	}
	if a.meetup != nil {
		if text, handled := a.meetup.bookingChoiceAction(ctx, act); handled {
			return text
		}
		if text, handled := a.meetup.selectAction(ctx, act); handled {
			return text
		}
	}
	if a.pending == nil {
		return a.resolvedMessage(act)
	}
	pact, ok := a.pending.FindByBatch(act.BatchID)
	if !ok {
		return a.resolvedMessage(act)
	}
	approve := act.Payload == "да"
	settled, err := a.pending.Resolve(pact.ID, act.Owner, approve)
	if err != nil {
		return pendingResolveErrorNote(err)
	}
	if settled.Kind == "meetup_booking" {
		defer func() { _ = a.pending.ScrubMeetup(settled.ID); _ = a.actions.DeleteBatch(act.BatchID) }()
	}
	if settled.Kind == "photo_action" {
		defer func() { _ = a.pending.ScrubPhoto(settled.ID); _ = a.actions.DeleteBatch(act.BatchID) }()
	}
	if settled.Kind == "order_send" && a.orderFlow != nil {
		if !approve {
			a.orderFlow.cancelSend(settled.Args)
			return "[internal note — do not quote, reply in the user's language] the person declined; nothing was sent to the venue. Reply in one short line."
		}
		return a.orderFlow.confirmedSend(ctx, settled.Owner, settled.Args)
	}
	if !approve && settled.Kind == "photo_action" {
		return "[photo action cancelled]"
	}
	if !approve {
		return fmt.Sprintf("[Действие «%s» отменено по просьбе человека]", settled.Summary)
	}
	if settled.Kind == "meetup_booking" {
		if a.meetup == nil || !a.cfg.Meetup || !a.skillGate(settled.Owner, "meetup") {
			return "[meetup disabled]"
		}
		return a.meetup.confirmedBooking(ctx, settled.Owner, settled.Args)
	}
	if settled.Kind == "photo_action" {
		if !a.cfg.PhotoActions || !a.skillGate(settled.TaskID, "photo_actions") {
			return "[photo action disabled]"
		}
		return a.runConfirmedPhotoAction(ctx, settled.Owner, settled.Args)
	}
	out, err := a.agent.RunConfirmedTool(ctx, settled.Kind, settled.Owner, settled.TaskID, settled.Args)
	if err != nil {
		return fmt.Sprintf("[Действие «%s» не выполнено: %s]", settled.Summary, err.Error())
	}
	resultJSON, merr := json.Marshal(out)
	if merr != nil {
		resultJSON = []byte(`"готово"`)
	}
	return fmt.Sprintf("[Действие «%s» выполнено] %s", settled.Summary, resultJSON)
}

func pendingResolveErrorNote(err error) string {
	switch {
	case errors.Is(err, pending.ErrExpired):
		return "[internal note — do not quote, reply in the user's language] [this confirmation already expired (over 30 minutes passed) — offer to redo it if still needed]"
	case errors.Is(err, pending.ErrSuperseded):
		return "[internal note — do not quote, reply in the user's language] [this card is no longer current — a newer one replaced it]"
	case errors.Is(err, pending.ErrResolved):
		return "[internal note — do not quote, reply in the user's language] [this was already answered]"
	default:
		return "[internal note — do not quote, reply in the user's language] [couldn't process the confirmation: " + err.Error() + "]"
	}
}
