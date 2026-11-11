package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/telegram"
)

// pollSender is implemented by a channel plugin (WhatsApp) that can start a
// native poll in a personal chat. Discovered by a type assertion, the same
// way group.Channel is, so other plugins remain unaffected.
type pollSender interface {
	SendPoll(ctx context.Context, to, question string, options []string) (nativeID string, err error)
}

// richManager renders agent.RichActions.ShowOptions per channel and persists
// the action ids a button press or numbered reply will resolve later.
type richManager struct {
	a       *app
	r       router
	groups  *groupManager // nil when ZIZ_GROUPS=off
	actions *action.Store
}

func newRichManager(a *app, r router, groups *groupManager) *richManager {
	return &richManager{a: a, r: r, groups: groups, actions: a.actions}
}

func (rm *richManager) ShowOptions(ctx context.Context, handle string, msg *group.Message, options rich.Options) error {
	owner, groupID, author := handle, "", ""
	if msg != nil {
		groupID, author = handle, msg.Author.ID
	}
	labels := make([]string, len(options.Items))
	payloads := make([]string, len(options.Items))
	imageURL, images := "", 0
	for i, it := range options.Items {
		choice := strings.TrimSpace(it.Choice)
		if choice == "" {
			choice = it.Title
		}
		payloads[i] = choice
		labels[i] = it.Title
		if it.ImageURL != "" {
			imageURL, images = it.ImageURL, images+1
		}
	}
	if images != 1 {
		imageURL = ""
	}
	batch, acts, err := rm.actions.CreateBatch(owner, groupID, author, labels, payloads)
	if err != nil {
		return err
	}

	switch {
	case strings.HasPrefix(handle, "tg:") || strings.HasPrefix(handle, "tgg:"):
		return rm.showTelegram(ctx, handle, options, acts, imageURL)
	case strings.HasPrefix(handle, "wag:"):
		return rm.showWhatsAppGroup(ctx, *msg, options)
	case strings.HasPrefix(handle, "wa:"):
		return rm.showWhatsAppPersonal(ctx, handle, options, batch, labels)
	default:
		return rm.r.Send(ctx, handle, options.Text())
	}
}

func telegramChatIDFromHandle(handle string) (int64, error) {
	id := strings.TrimPrefix(strings.TrimPrefix(handle, "tgg:"), "tg:")
	return strconv.ParseInt(id, 10, 64)
}

func (rm *richManager) showTelegram(ctx context.Context, handle string, options rich.Options, acts []action.Action, imageURL string) error {
	if rm.r.tg == nil {
		return errors.New("telegram не подключён")
	}
	chatID, err := telegramChatIDFromHandle(handle)
	if err != nil {
		return err
	}
	rows := make([][]telegram.InlineButton, 0, len(options.Items))
	for i, it := range options.Items {
		row := []telegram.InlineButton{{Text: fmt.Sprintf("Выбрать %d", i+1), Data: "opt:" + acts[i].ID}}
		if it.URL != "" {
			row = append(row, telegram.InlineButton{Text: "🎟 Билеты", URL: it.URL})
		}
		rows = append(rows, row)
	}
	text := options.Text()
	if imageURL != "" {
		return rm.r.tg.SendCardPhoto(ctx, chatID, imageURL, text, rows)
	}
	return rm.r.tg.SendCard(ctx, chatID, text, rows)
}

// showWhatsAppPersonal sends a clean numbered text (ordinary WhatsApp
// buttons and list messages are not reliable for a linked account) and, when
// a poll-capable plugin is connected, also a native poll bound to the same
// actions — either reply resolves the card.
func (rm *richManager) showWhatsAppPersonal(ctx context.Context, handle string, options rich.Options, batch action.Batch, labels []string) error {
	if err := rm.r.Send(ctx, handle, optionsWithLinks(options)); err != nil {
		return err
	}
	for _, p := range rm.r.plugins {
		if wa, ok := p.(pollSender); ok {
			nativeID, err := wa.SendPoll(ctx, handle, options.Title, labels)
			if err != nil {
				rm.a.log.Warn("whatsapp: send options poll", "err", err)
				return nil
			}
			return rm.actions.BindNativePoll(batch.ID, nativeID)
		}
	}
	return nil
}

func (rm *richManager) showWhatsAppGroup(ctx context.Context, msg group.Message, options rich.Options) error {
	if rm.groups == nil {
		return errors.New("группы выключены")
	}
	ch := rm.groups.channel("whatsapp")
	if ch == nil {
		return errors.New("канал группы whatsapp не подключён")
	}
	return rm.groups.reply(ctx, ch, msg, optionsWithLinks(options), msg.ReplyTo)
}

// optionsWithLinks appends any per-item ticket/booking links that
// Options.Text omits (Telegram shows them as a button instead) and the
// numbered-reply hint a text-only channel needs instead of buttons.
func optionsWithLinks(options rich.Options) string {
	var b strings.Builder
	b.WriteString(options.Text())
	for i, it := range options.Items {
		if it.URL == "" {
			continue
		}
		fmt.Fprintf(&b, "\n%d) [🎟 Билеты](%s)", i+1, it.URL)
	}
	b.WriteString("\n\nОтветь цифрой.")
	return b.String()
}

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
	switch {
	case errors.Is(err, action.ErrForbidden):
		name := firstNonEmpty(m.FirstName, m.Username)
		_ = r.tg.AnswerCallbackAlert(ctx, m.CallbackID, "Это выбор для "+name)
		return
	case errors.Is(err, action.ErrExpired):
		_ = r.tg.AnswerCallback(ctx, m.CallbackID, "Карточка устарела")
		return
	case err != nil:
		_ = r.tg.AnswerCallback(ctx, m.CallbackID, "Не получилось")
		return
	}
	_ = r.tg.AnswerCallback(ctx, m.CallbackID, "")
	if groupID == "" {
		a.incoming(d, r, owner, act.Payload)
		return
	}
	if manager, ok := a.agentGroupActions(); ok {
		manager.Incoming(group.Message{
			Channel: "telegram", GroupID: groupID,
			Author:         group.Author{ID: author, Name: firstNonEmpty(m.FirstName, m.Username)},
			Text:           act.Payload,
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
	a.incoming(d, r, owner, act.Payload)
}
