package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/widget"
)

// cardDedupWindow is how long an unanswered show_options card blocks an
// identical replacement — long enough to cover a person taking a moment to
// decide, short enough that a genuinely new card (hours later) isn't stuck.
const cardDedupWindow = 30 * time.Minute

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

// SendBriefingNow implements agent.BriefingSender (send_briefing_now): it
// composes the briefing text itself and delivers it through the exact same
// briefingSender.Send the daily schedule uses (widget-or-text, exactly one
// message), so an on-demand request never duplicates a scheduled one.
func (rm *richManager) SendBriefingNow(ctx context.Context, handle string) error {
	text, err := rm.a.agent.Briefing(ctx, handle)
	if err != nil {
		return err
	}
	return briefingSender{a: rm.a, r: rm.r}.Send(ctx, handle, text)
}

func (rm *richManager) ShowOptions(ctx context.Context, handle string, msg *group.Message, options rich.Options) error {
	return rm.showOptions(ctx, handle, msg, options, "")
}

// AskChoice renders compact server-owned buttons for a quick answer. It uses
// the same persisted action batches as show_options; only Telegram's layout
// differs, while WhatsApp and iMessage retain their safe numbered fallback.
func (rm *richManager) AskChoice(ctx context.Context, handle string, msg *group.Message, choices rich.Choices) error {
	items := make([]rich.Option, len(choices.Buttons))
	for i, button := range choices.Buttons {
		items[i] = rich.Option{Title: button.Label, Choice: button.Value}
	}
	kind := "button"
	if choices.Confirmation {
		kind = "button_confirm"
	}
	return rm.showOptions(ctx, handle, msg, rich.Options{Title: choices.Title, Items: items}, kind)
}

// showOptions creates the opaque action batch shared by detailed cards and
// compact buttons. forcedKind is empty for the original show_options flow.
func (rm *richManager) showOptions(ctx context.Context, handle string, msg *group.Message, options rich.Options, forcedKind string) error {
	// A mobile-originated turn captures the card as mobile "choices"/"link"
	// instead of actually sending it — see mobileapi.Capture. The app has no
	// groups, so this only ever applies to a personal card.
	if msg == nil {
		if cap, ok := mobileapi.CaptureFrom(ctx); ok && handle == cap.Owner {
			items := make([]mobileapi.OptionItem, len(options.Items))
			for i, it := range options.Items {
				items[i] = mobileapi.OptionItem{Title: it.Title, Choice: it.Choice, URL: it.URL}
			}
			cap.AddOptions(options.Title, items)
			return nil
		}
		// Went out for real over a messenger — still worth a plain-text line
		// in the mobile journal, so the app's history shows it happened too.
		if rm.a.mobile != nil {
			_ = rm.a.mobile.journal.Append(handle, mobileapi.JournalEntry{Role: "assistant", Channel: "messenger", Text: options.Text(), At: rm.a.now()})
		}
	}
	owner, groupID, author := handle, "", ""
	if msg != nil {
		groupID, author = handle, msg.Author.ID
	}
	labels := make([]string, len(options.Items))
	payloads := make([]string, len(options.Items))
	imageURL, images := "", 0

	// A Да/Нет card gets its payload fixed by the server, not the model: the
	// confirm note wrapped around the resolved choice (resolvedMessage) and
	// explicitYes both key off a literal "да"/"нет", regardless of whatever
	// text or emoji the model put in Choice/Title.
	kind := "options"
	if yes, no, ok := confirmShape(options.Items); ok {
		options.Items[yes].Choice, options.Items[no].Choice = "да", "нет"
		kind = "confirm"
	}
	if forcedKind != "" {
		kind = forcedKind
	}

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

	// Don't resend the identical card while the person hasn't answered the
	// one already on screen (bug fix: a model that re-asks on every reply
	// used to spam a fresh card each time).
	signature := action.Signature(options.Title, labels)
	if _, dup := rm.actions.RecentUnanswered(owner, groupID, author, signature, cardDedupWindow, rm.a.now()); dup {
		return rich.ErrAlreadyShown
	}

	batch, acts, err := rm.actions.CreateBatch(owner, groupID, author, signature, kind, options.Title, labels, payloads)
	if err != nil {
		return err
	}

	switch {
	case strings.HasPrefix(handle, "tg:") || strings.HasPrefix(handle, "tgg:"):
		if strings.HasPrefix(kind, "button") && !rm.a.cfg.Buttons {
			return rm.r.Send(ctx, handle, numberedOptions(options, rm.a.userLang(handle)))
		}
		return rm.showTelegram(ctx, handle, options, batch, acts, imageURL)
	case strings.HasPrefix(handle, "wag:"):
		return rm.showWhatsAppGroup(ctx, *msg, options)
	case strings.HasPrefix(handle, "wa:"):
		if strings.HasPrefix(kind, "button") && (!rm.a.cfg.Buttons || len(options.Items) == 1) {
			return rm.r.Send(ctx, handle, numberedOptions(options, rm.a.userLang(handle)))
		}
		return rm.showWhatsAppPersonal(ctx, handle, options, batch, labels)
	default:
		// iMessage (and any other handle this router doesn't special-case)
		// has no buttons, poll or widget — PlainList is the entire message
		// the person sees, hint included, so there is nothing else to send.
		return rm.r.Send(ctx, handle, options.PlainList())
	}
}

func numberedOptions(options rich.Options, lang string) string {
	return options.Text() + "\n\n" + i18n.T(lang, "rich.answer_with_number")
}

func telegramChatIDFromHandle(handle string) (int64, error) {
	id := strings.TrimPrefix(strings.TrimPrefix(handle, "tgg:"), "tg:")
	return strconv.ParseInt(id, 10, 64)
}

// showTelegram sends the task-13 button card, unless ZIZ_TG_WIDGETS is on
// and this is a private chat — then it tries a live Telegram Widget first
// (task 14) and only falls back to the card if that fails for any reason
// (too many items, oversized chat_data, sendWidget error, …).
func (rm *richManager) showTelegram(ctx context.Context, handle string, options rich.Options, batch action.Batch, acts []action.Action, imageURL string) error {
	if rm.r.tg == nil {
		return errors.New("[internal note — do not quote, reply in the user's language] Telegram is not connected")
	}
	chatID, err := telegramChatIDFromHandle(handle)
	if err != nil {
		return err
	}
	// A photo card has no equivalent inside a widget (no network, only
	// data:/inline SVG images) — the existing SendCardPhoto below already
	// handles it well, so only try the widget when there's no image.
	compact := strings.HasPrefix(batch.Kind, "button")
	if rm.a.cfg.TGWidgets && !compact && !options.Ephemeral && imageURL == "" && strings.HasPrefix(handle, "tg:") {
		werr := rm.showTelegramWidget(ctx, chatID, batch, options, acts)
		if werr == nil {
			return nil
		}
		rm.a.log.Warn("widget: falling back to button card", "err", werr)
	}
	lang := rm.a.userLang(handle)
	rows := make([][]telegram.InlineButton, 0, len(options.Items))
	if compact {
		for i, it := range options.Items {
			if len(rows) == 0 || len(rows[len(rows)-1]) == 3 {
				rows = append(rows, nil)
			}
			rows[len(rows)-1] = append(rows[len(rows)-1], telegram.InlineButton{Text: it.Title, Data: "btn:" + acts[i].ID})
		}
		return rm.r.tg.SendCard(ctx, chatID, options.Title, rows)
	}
	for i, it := range options.Items {
		row := []telegram.InlineButton{{Text: i18n.T(lang, "rich.select_n", i+1), Data: "opt:" + acts[i].ID}}
		if it.URL != "" {
			row = append(row, telegram.InlineButton{Text: i18n.T(lang, "rich.tickets_button"), URL: it.URL})
		}
		if it.MapURL != "" {
			row = append(row, telegram.InlineButton{Text: i18n.T(lang, "rich.map_button"), URL: it.MapURL})
		}
		rows = append(rows, row)
	}
	text := options.Text()
	if imageURL != "" {
		return rm.r.tg.SendCardPhoto(ctx, chatID, imageURL, text, rows)
	}
	return rm.r.tg.SendCard(ctx, chatID, text, rows)
}

// confirmShape detects the show_options Да/Нет confirmation shape (see
// persona.go) from the two items' visible TITLES, not Choice — the model's
// Choice text is whatever it wrote and must not be trusted; the server is
// the one that decides this is a confirm card and then overwrites Choice to
// a canonical "да"/"нет" (see ShowOptions). Titles are normalized by
// stripping leading/trailing non-letter characters (emoji like ✅/❌) before
// comparing, so "✅ Да"/"❌ Нет" is still recognized.
func confirmShape(items []rich.Option) (yes, no int, ok bool) {
	if len(items) != 2 {
		return 0, 0, false
	}
	t0 := normalizeYesNo(items[0].Title)
	t1 := normalizeYesNo(items[1].Title)
	switch {
	case t0 == "да" && t1 == "нет":
		return 0, 1, true
	case t0 == "нет" && t1 == "да":
		return 1, 0, true
	default:
		return 0, 0, false
	}
}

// normalizeYesNo strips leading/trailing non-letter characters (emoji,
// punctuation, spaces) and lowercases, so "✅ Да", "Да!", "да" all compare
// equal.
func normalizeYesNo(title string) string {
	title = strings.TrimFunc(title, func(r rune) bool { return !unicode.IsLetter(r) })
	return strings.ToLower(strings.TrimSpace(title))
}

func (rm *richManager) showTelegramWidget(ctx context.Context, chatID int64, batch action.Batch, options rich.Options, acts []action.Action) error {
	if batch.Kind == "confirm" {
		yes, no := 0, 1
		if acts[0].Payload != "да" {
			yes, no = 1, 0
		}
		return rm.sendWidget(ctx, chatID, batch, widget.Confirm,
			widget.ConfirmData{Question: options.Title, YesID: acts[yes].ID, NoID: acts[no].ID}, 1)
	}
	if len(options.Items) > 6 {
		return fmt.Errorf("widget: %d options is over the widget's 6-row limit", len(options.Items))
	}
	items := make([]widget.OptionsDataItem, len(options.Items))
	for i, it := range options.Items {
		items[i] = widget.OptionsDataItem{Title: it.Title, Subtitle: it.Subtitle, Price: it.Price, URL: it.URL, MapURL: it.MapURL, ID: acts[i].ID}
	}
	return rm.sendWidget(ctx, chatID, batch, widget.Options, widget.OptionsData{Title: options.Title, Items: items, Note: options.Note}, len(items))
}

// widgetData is satisfied by every internal/widget chat_data type.
type widgetData interface{ Marshal() (string, error) }

func (rm *richManager) sendWidget(ctx context.Context, chatID int64, batch action.Batch, kind widget.Kind, data widgetData, rows int) error {
	chatData, err := data.Marshal()
	if err != nil {
		return err
	}
	html, err := widget.HTML(kind)
	if err != nil {
		return err
	}
	width, height := widget.Size(kind, rows)
	messageID, err := rm.r.tg.SendWidget(ctx, chatID, html, width, height, chatData, "", true)
	if err != nil {
		return err
	}
	return rm.actions.BindWidget(batch.ID, chatID, messageID, chatData)
}

// showWhatsAppPersonal sends a clean numbered text (ordinary WhatsApp
// buttons and list messages are not reliable for a linked account) and, when
// a poll-capable plugin is connected, also a native poll bound to the same
// actions — either reply resolves the card.
func (rm *richManager) showWhatsAppPersonal(ctx context.Context, handle string, options rich.Options, batch action.Batch, labels []string) error {
	if err := rm.r.Send(ctx, handle, optionsWithLinks(options, rm.a.userLang(handle))); err != nil {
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
		return errors.New("[internal note — do not quote, reply in the user's language] groups are disabled")
	}
	ch := rm.groups.channel("whatsapp")
	if ch == nil {
		return errors.New("[internal note — do not quote, reply in the user's language] WhatsApp group channel is not connected")
	}
	return rm.groups.reply(ctx, ch, msg, optionsWithLinks(options, rm.a.userLang(msg.GroupID)), msg.ReplyTo)
}

// optionsWithLinks appends any per-item ticket/booking links that
// Options.Text omits (Telegram shows them as a button instead) and the
// numbered-reply hint a text-only channel needs instead of buttons.
func optionsWithLinks(options rich.Options, lang string) string {
	var b strings.Builder
	b.WriteString(options.Text())
	for i, it := range options.Items {
		if it.URL != "" {
			fmt.Fprintf(&b, "\n%d) [%s](%s)", i+1, i18n.T(lang, "rich.tickets_button"), it.URL)
		}
		if it.MapURL != "" {
			fmt.Fprintf(&b, "\n%d) [%s](%s)", i+1, i18n.T(lang, "rich.map_button"), it.MapURL)
		}
	}
	b.WriteString("\n\n" + i18n.T(lang, "rich.answer_with_number"))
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
	text := a.resolvedMessage(act)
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
	a.incoming(d, r, owner, a.resolvedMessage(act))
}

// resolvedMessage wraps a resolved confirm-card choice in the note the
// model must act on immediately ("[Нажал «Да» в карточке «<title>»] да") so
// a tap behaves exactly like the person typing that line themselves — no
// second confirmation. Any other card (plain options, numbered reply) is
// fed back as-is: its payload already reads like a normal chosen answer.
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
