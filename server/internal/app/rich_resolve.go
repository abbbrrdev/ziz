package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/widget"
)

// handleTelegramOption resolves a show_options button press (opt:<id>) and
// feeds the chosen option back to the agent, exactly as if the person had
// typed it. In a group, only the author of the request may choose.
func (a *app) handleTelegramOption(ctx context.Context, d *dispatcher, r router, m telegram.Message, actionID string) {
	owner, groupID, author := fmt.Sprintf("tg:%d", m.ChatID), "", ""
	if m.ChatType == "group" || m.ChatType == "supergroup" {
		groupID = fmt.Sprintf("tgg:%d", m.ChatID)
		owner, author = groupID, fmt.Sprintf("tg:%d", m.UserID)
	}
	act, err := a.actions.Resolve(actionID, owner, groupID, author)
	tapperLang := a.userLang(fmt.Sprintf("tg:%d", m.UserID))
	switch {
	case errors.Is(err, action.ErrForbidden):
		name := firstNonEmpty(m.FirstName, m.Username)
		_ = r.tg.AnswerCallbackAlert(ctx, m.CallbackID, i18n.T(tapperLang, "rich.choice_for_other", name))
		return
	case errors.Is(err, action.ErrExpired):
		_ = r.tg.AnswerCallback(ctx, m.CallbackID, i18n.T(tapperLang, "rich.card_expired"))
		return
	case err != nil:
		_ = r.tg.AnswerCallback(ctx, m.CallbackID, i18n.T(tapperLang, "rich.failed"))
		return
	}
	if m.MessageID != 0 {
		if err := r.tg.ClearMessageButtons(ctx, m.ChatID, m.MessageID); err != nil {
			a.log.Warn("telegram: clear chosen buttons", "err", err)
		}
	}
	_ = r.tg.AnswerCallback(ctx, m.CallbackID, "")
	if groupID == "" && a.handleOAuthNoticeAction(ctx, r, owner, act) {
		return
	}
	text := a.resolveAction(ctx, act)
	if groupID == "" {
		a.incomingNamed(d, r, owner, text, m.FirstName)
		return
	}
	if manager, ok := a.agentGroupActions(); ok {
		manager.Incoming(group.Message{
			Channel: "telegram", GroupID: groupID,
			Author:         group.Author{ID: author, Name: firstNonEmpty(m.FirstName, m.Username)},
			Text:           text,
			AddressedToZiz: true,
		})
	}
}

// handleTelegramWidgetQuery resolves a tap inside a live Telegram Widget
// (task 14): the widget's own JS already sent the short internal/action id
// via TelegramWidget.request, so this is ResolveWidget's job, not ours — we
// only answer within Telegram's 15s window and, on success, feed the agent
// the same payload a button press or typed reply would have. Widgets are
// production-ready only in a private chat, so there is no group branch here.
func (a *app) handleTelegramWidgetQuery(ctx context.Context, d *dispatcher, r router, m telegram.Message) {
	owner := fmt.Sprintf("tg:%d", m.ChatID)
	if a.kinoSeatmaps != nil {
		if info, ok := a.kinoSeatmaps.get(m.ChatID, m.WidgetMessageID); ok {
			a.handleKinoSeatmapTap(ctx, r, m, info)
			return
		}
	}
	act, err := a.actions.ResolveWidget(m.WidgetData, owner, m.ChatID, m.WidgetMessageID)
	switch {
	case errors.Is(err, action.ErrExpired):
		_ = r.tg.AnswerWidgetQuery(ctx, m.WidgetQueryID, "expired")
		return
	case errors.Is(err, action.ErrForbidden), errors.Is(err, action.ErrNotFound):
		_ = r.tg.AnswerWidgetQuery(ctx, m.WidgetQueryID, "forbidden")
		return
	case err != nil:
		_ = r.tg.AnswerWidgetQuery(ctx, m.WidgetQueryID, "error")
		return
	}
	_ = r.tg.AnswerWidgetQuery(ctx, m.WidgetQueryID, "ok")
	a.updateWidgetAfterTap(ctx, r, act)
	a.incoming(d, r, owner, a.resolveAction(ctx, act))
}

// resolvedMessage wraps a resolved confirm-card choice in the note the
// model must act on immediately ("[Нажал «Да» в карточке «<title>»] да") so
// a tap behaves exactly like the person typing that line themselves — no
// second confirmation. Any other card (plain options, numbered reply) is
// fed back as-is: its payload already reads like a normal chosen answer.
// Called only by resolveAction (confirm.go) as its fallback for a card that
// isn't a pending external action.
func (a *app) resolvedMessage(act action.Action) string {
	b, ok := a.actions.Batch(act.BatchID)
	if !ok || (b.Kind != "confirm" && b.Kind != "button_confirm") {
		return act.Payload
	}
	display := act.Payload
	for i, id := range b.Actions {
		if id == act.ID && i < len(b.Labels) {
			display = b.Labels[i]
			break
		}
	}
	return fmt.Sprintf("[Нажал «%s» в карточке «%s»] %s", display, b.Title, act.Payload)
}

// updateWidgetAfterTap makes the widget "come alive" after a tap: the
// options template highlights the chosen row, the confirm template swaps
// its buttons for the result — both from the SAME chat_data shape the
// widget was created with (editMessageWidgetData replaces chat_data
// wholesale, so this reads the last snapshot back rather than guessing it).
// Best-effort: a failure here still lets the agent react normally in chat.
func (a *app) updateWidgetAfterTap(ctx context.Context, r router, act action.Action) {
	b, ok := a.actions.Batch(act.BatchID)
	if !ok || b.WidgetMessageID == 0 {
		return
	}
	var next string
	switch widget.Kind(b.Kind) {
	case widget.Options:
		var data widget.OptionsData
		if err := json.Unmarshal([]byte(b.WidgetData), &data); err != nil {
			a.log.Warn("widget: decode options chat_data", "err", err)
			return
		}
		data.Sel = act.ID
		js, err := data.Marshal()
		if err != nil {
			a.log.Warn("widget: re-marshal options chat_data", "err", err)
			return
		}
		next = js
	case widget.Confirm:
		var data widget.ConfirmData
		if err := json.Unmarshal([]byte(b.WidgetData), &data); err != nil {
			a.log.Warn("widget: decode confirm chat_data", "err", err)
			return
		}
		if act.ID == data.YesID {
			data.Done = "yes"
		} else {
			data.Done = "no"
		}
		js, err := data.Marshal()
		if err != nil {
			a.log.Warn("widget: re-marshal confirm chat_data", "err", err)
			return
		}
		next = js
	default:
		return
	}
	if err := r.tg.EditWidgetData(ctx, b.WidgetChatID, b.WidgetMessageID, next, ""); err != nil {
		a.log.Warn("widget: edit after tap", "err", err)
		return
	}
	if err := a.actions.UpdateWidgetData(b.ID, next); err != nil {
		a.log.Warn("widget: save updated chat_data", "err", err)
	}
}
