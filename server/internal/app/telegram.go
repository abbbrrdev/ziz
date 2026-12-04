package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
)

// startTelegram polls getUpdates and dispatches every kind of Telegram
// update Ziz understands: callback/widget taps, operator replies, group
// messages, and private text/voice/location.
func (a *app) startTelegram(ctx context.Context, d *dispatcher, r router, groups *groupManager, wg *sync.WaitGroup) {
	if r.tg == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		usernames := newTelegramUsernameIndex()
		// Skip what piled up while Ziz was offline for long; answer recent messages.
		for m := range r.tg.Poll(ctx, time.Now().Add(-10*time.Minute)) {
			if a.business != nil && m.BusinessConnection != nil {
				a.business.connection(m.BusinessConnection)
				continue
			}
			if a.business != nil && a.business.altegio != nil && (strings.HasPrefix(m.CallbackData, "as:") || strings.HasPrefix(m.CallbackData, "ba:")) {
				a.business.deletion.withActive(func() {
					if strings.HasPrefix(m.CallbackData, "as:") {
						a.business.altegio.ownerCallback(ctx, m)
					} else {
						a.business.altegio.callback(ctx, m)
					}
				})
				continue
			}
			if a.business != nil && a.business.deletion != nil && strings.HasPrefix(m.CallbackData, "bd:") {
				a.business.deletion.callback(ctx, m)
				continue
			}
			if a.business != nil && a.business.booking != nil && strings.HasPrefix(m.CallbackData, "bm:") {
				a.business.deletion.withActive(func() { a.business.companyBookingCallback(ctx, m) })
				continue
			}
			if a.business != nil && strings.HasPrefix(m.CallbackData, "bs:") {
				if a.business.deletion != nil {
					a.business.deletion.withActive(func() { a.business.companySetupCallback(ctx, m) })
				}
				continue
			}
			if a.business != nil && (m.BusinessConnectionID != "" || len(m.BusinessDeletedIDs) > 0) {
				if a.business.deletion != nil {
					a.business.deletion.withActive(func() { a.business.incoming(ctx, m) })
				} else {
					a.business.incoming(ctx, m)
				}
				continue
			}
			if a.business != nil && strings.HasPrefix(m.CallbackData, "biz:") {
				a.business.callback(ctx, m)
				continue
			}
			if groups != nil && m.PollAnswer != nil {
				groups.NativeVoteWithName("telegram", m.PollAnswer.PollID, fmt.Sprintf("tg:%d", m.UserID), firstNonEmpty(m.FirstName, m.Username), m.PollAnswer.OptionIDs)
				continue
			}
			if m.GroupLeft {
				if a.meetup != nil {
					if err := a.meetup.forgetGroup(fmt.Sprintf("tgg:%d", m.ChatID)); err != nil {
						a.log.Warn("meetup group cleanup failed")
					}
				}
				continue
			}
			if groups != nil && m.Joined {
				groups.Joined(group.Message{Channel: "telegram", GroupID: fmt.Sprintf("tgg:%d", m.ChatID)})
				continue
			}
			if strings.HasPrefix(m.CallbackData, "lch:") && a.liveCallHold != nil {
				a.liveCallHold.callback(ctx, m)
				continue
			}
			if id, ok := strings.CutPrefix(m.CallbackData, "opt:"); ok {
				a.handleTelegramOption(ctx, d, r, m, id)
				continue
			}
			if id, ok := strings.CutPrefix(m.CallbackData, "btn:"); ok {
				a.handleTelegramOption(ctx, d, r, m, id)
				continue
			}
			if m.WidgetQueryID != "" {
				a.handleTelegramWidgetQuery(ctx, d, r, m)
				continue
			}
			if a.business != nil && a.business.altegio != nil && m.ChatID == m.UserID && m.UserID != 0 && m.CallbackData == "" && m.Text != "" {
				handled := false
				a.business.deletion.withActive(func() { handled = a.business.altegio.ownerText(ctx, m.ChatID, m.UserID, m.Text) })
				if handled {
					continue
				}
			}
			if a.handleUsageCommand(ctx, r, fmt.Sprintf("tg:%d", m.UserID), m.Text) {
				continue
			}
			if fmt.Sprintf("tg:%d", m.ChatID) == a.cfg.OperatorChat {
				if m.CallbackData != "" {
					if strings.HasPrefix(m.CallbackData, "hero_yes:") || strings.HasPrefix(m.CallbackData, "hero_no:") {
						a.handleHeroModeration(ctx, r, fmt.Sprintf("tg:%d", m.UserID), m.CallbackID, m.CallbackData)
						continue
					}
					if strings.HasPrefix(m.CallbackData, "recipe_approve:") || strings.HasPrefix(m.CallbackData, "recipe_reject:") {
						a.handleRecipeModeration(ctx, r, fmt.Sprintf("tg:%d", m.UserID), m.CallbackID, m.CallbackData)
						continue
					}
					if id, ok := strings.CutPrefix(m.CallbackData, "ticket_take:"); ok {
						a.operatorMessage(ctx, d, r, fmt.Sprintf("tg:%d", m.UserID), "/take #"+id)
						_ = r.tg.AnswerCallback(ctx, m.CallbackID, i18n.T(a.userLang(fmt.Sprintf("tg:%d", m.UserID)), "operator.ticket_taken"))
					}
					continue
				}
				operatorText := m.Text
				if !strings.HasPrefix(operatorText, "#") && m.ReplyText != "" {
					if id := ticketIDFromText(m.ReplyText); id != "" {
						if strings.HasPrefix(operatorText, "/done") || strings.HasPrefix(operatorText, "/cancel") || strings.HasPrefix(operatorText, "/take") {
							operatorText = strings.Fields(operatorText)[0] + " #" + id + strings.TrimPrefix(operatorText, strings.Fields(operatorText)[0])
						} else {
							operatorText = "#" + id + " " + operatorText
						}
					}
				}
				a.operatorMessage(ctx, d, r, fmt.Sprintf("tg:%d", m.UserID), operatorText)
				continue
			}
			if m.ChatType != "private" {
				if groups != nil && (m.ChatType == "group" || m.ChatType == "supergroup") && (m.Text != "" || m.Photo != nil) {
					groupID := fmt.Sprintf("tgg:%d", m.ChatID)
					text := strings.TrimSpace(m.Text)
					lower := strings.ToLower(text)
					mentioned := a.telegramBot != "" && strings.Contains(lower, "@"+strings.ToLower(a.telegramBot))
					command := strings.HasPrefix(lower, "/ziz")
					if a.cfg.Groups == "test" && (lower == "/ziz id" || strings.HasPrefix(lower, "/ziz id@")) {
						_ = groups.reply(ctx, groups.channel("telegram"), group.Message{Channel: "telegram", GroupID: groupID}, "ID этой группы: "+groupID, strconv.FormatInt(m.MessageID, 10))
						continue
					}
					msg := group.Message{Channel: "telegram", GroupID: groupID, GroupTitle: m.ChatTitle, Author: group.Author{ID: fmt.Sprintf("tg:%d", m.UserID), Name: firstNonEmpty(m.FirstName, m.Username)}, Text: text, At: m.Date, AddressedToZiz: mentioned || command || imessageStartsWithZiz(text), ReplyToZiz: m.ReplyToBot && a.telegramBot != "" && strings.EqualFold(m.ReplyToUsername, a.telegramBot), QuotedText: m.ReplyText, ReplyTo: strconv.FormatInt(m.MessageID, 10)}
					usernames.observe(groupID, msg.Author, m.Username)
					msg.MentionedAuthors = append(msg.MentionedAuthors, usernames.resolve(groupID, m.MentionedUsernames)...)
					if m.ReplyAuthor.ID != 0 {
						msg.ReplyAuthor = group.Author{ID: fmt.Sprintf("tg:%d", m.ReplyAuthor.ID), Name: firstNonEmpty(m.ReplyAuthor.FirstName, m.ReplyAuthor.Username)}
					}
					for _, user := range m.MentionedUsers {
						msg.MentionedAuthors = append(msg.MentionedAuthors, group.Author{ID: fmt.Sprintf("tg:%d", user.ID), Name: firstNonEmpty(user.FirstName, user.Username)})
					}
					if m.Photo != nil && (msg.AddressedToZiz || msg.ReplyToZiz) {
						if image, err := r.tg.DownloadFile(ctx, m.Photo.FileID); err == nil {
							msg.Image, msg.ImageMIME = image, m.Photo.MIME
						} else {
							a.log.Warn("telegram: download photo", "err", err)
						}
					}
					groups.Incoming(msg)
				}
				continue
			}
			handle := fmt.Sprintf("tg:%d", m.ChatID)
			if hint := telegramLangHint(m.LanguageCode); hint != "" {
				if err := a.store.SeedLangFromHint(handle, hint); err != nil {
					a.log.Warn("lang: seed from telegram hint", "err", err)
				}
			}
			var ids []string
			if m.Username != "" {
				ids = append(ids, "@"+m.Username)
				// getChat cannot resolve an arbitrary personal user's @username —
				// build the table from every incoming message instead, so mobile
				// sign-in (internal/mobileapi) can look it up later.
				if a.mobile != nil {
					if err := a.mobile.usernames.Set(m.Username, handle); err != nil {
						a.log.Warn("mobile: save telegram username", "err", err)
					}
				}
			}
			if m.Location != nil {
				a.incomingLocation(d, r, handle, m.Location.Lat, m.Location.Lon, ids...)
				continue
			}
			if m.Voice != nil {
				if m.Voice.Duration > MaxVoiceDuration {
					a.incoming(d, r, handle, "[Я отправил голосовое длиннее 3 минут. Вежливо попроси прислать покороче или написать текстом.]", ids...)
					continue
				}
				audio, err := r.tg.DownloadFile(ctx, m.Voice.FileID)
				if err != nil {
					a.log.Error("telegram: download voice", "err", err)
					a.incoming(d, r, handle, "[Я отправил голосовое, но скачать не получилось — технический сбой. "+
						"Вежливо попроси прислать ещё раз или написать текстом.]", ids...)
					continue
				}
				a.incomingVoiceDuration(d, r, handle, audio, m.Voice.MIME, m.Voice.Duration, ids...)
				continue
			}
			if m.Photo != nil {
				if !a.allowed(d, r, handle, "", ids) {
					continue
				}
				image, err := r.tg.DownloadFile(ctx, m.Photo.FileID)
				if err != nil {
					a.log.Error("telegram: download photo", "err", err)
					a.incoming(d, r, handle, "[Я отправил фото, но скачать его не получилось. Вежливо попроси прислать ещё раз.]", ids...)
					continue
				}
				if a.business != nil && a.business.deletion != nil {
					handled := false
					a.business.deletion.withActive(func() {
						handled = a.business.companyPricePhoto(ctx, m.ChatID, m.UserID, image, m.Photo.MIME, m.Photo.Caption)
					})
					if handled {
						continue
					}
				}
				a.detectLang(handle, m.Photo.Caption)
				a.incomingPhoto(d, r, handle, image, m.Photo.MIME, m.Photo.Caption, ids...)
				continue
			}
			// A statement is the one non-image document Ziz currently accepts.
			// It is downloaded only after the sender is allow-listed and never
			// written to disk (internal/statements parses the bytes in memory).
			if m.Document != nil {
				if !a.cfg.Statements {
					continue
				}
				if !a.allowed(d, r, handle, "", ids) {
					continue
				}
				if !isStatementPDF(m.Document.MIME, m.Document.FileName) {
					_ = r.Send(ctx, handle, i18n.T(a.userLang(handle), "statements.ask_for_pdf"))
					continue
				}
				pdf, err := r.tg.DownloadFile(ctx, m.Document.FileID)
				if err != nil {
					a.log.Error("telegram: download statement", "err", err)
					_ = r.Send(ctx, handle, i18n.T(a.userLang(handle), "statements.download_failed"))
					continue
				}
				a.incomingStatement(ctx, d, r, handle, pdf, ids...)
				continue
			}
			if a.business != nil && a.business.ownerText(ctx, m.ChatID, m.UserID, m.Text) {
				continue
			}
			if m.Forwarded && strings.TrimSpace(m.Text) != "" {
				a.incomingForwarded(d, r, handle, m.Text, ids...)
				continue
			}
			// m.Text, not the (possibly substituted below) text var: a forwarded
			// message already `continue`d above, so this is always the
			// person's own words, genuine input for language detection.
			a.detectLang(handle, m.Text)
			text := m.Text
			if a.statements != nil && a.statements.HandleText(ctx, r, handle, text) {
				continue
			}
			if strings.HasPrefix(text, "/start") {
				parts := strings.Fields(text)
				if len(parts) == 2 && strings.HasPrefix(parts[1], "recipe_") {
					text = "рецепт " + strings.TrimPrefix(parts[1], "recipe_")
				} else if len(parts) == 2 {
					// Keep the start payload intact for an invite code. It is
					// consumed by app/onboarding before chat dispatch.
					text = "/start " + parts[1]
				} else {
					text = "Привет! (я только что открыл бота" + nameHint(m.FirstName) + ")"
				}
			}
			text = a.withDocumentReplyContext(text, m.ReplyText)
			a.incomingNamed(d, r, handle, text, m.FirstName, ids...)
		}
	}()
}
