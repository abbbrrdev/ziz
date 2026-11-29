package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

const businessSummaryDelay = time.Second

var (
	businessExcludeRE = regexp.MustCompile(`(?i)^\s*не\s+трогай\s+чат\s+с\s+(.+?)\s*$`)
	businessAwayRE    = regexp.MustCompile(`(?i)(?:я\s+на\s+встрече|меня\s+нет).*?\bдо\s+(\d{1,2}):(\d{2})\b`)
)

// businessManager keeps Telegram Business traffic isolated from the normal
// dispatcher and store. Its only outgoing path is a button/explicit-text
// confirmation from the connection owner.
type businessManager struct {
	a        *app
	tg       *telegram.Client
	store    *business.Store
	profiles *businessmode.Store
	setup    *businessmode.Setup
	handoff  *companyHandoff
	booking  *businessmode.BookingFlow
	reports  *businessmode.Reports
	deletion *companyDeletion
	altegio  *companyAltegio
	mu       sync.Mutex
	timer    map[int64]*time.Timer
}

func (a *app) startBusiness(ctx context.Context, r router, wg *sync.WaitGroup) error {
	if (!a.cfg.TGBusiness && !a.cfg.BusinessMode) || r.tg == nil {
		return nil
	}
	if len(a.cfg.SecretKey) != 32 {
		a.log.Error("telegram business выключен: нужен ZIZ_SECRET_KEY (32 байта base64) для шифрования data/business.json")
		return nil
	}
	store, err := business.Open(a.cfg.DataDir, a.cfg.TGBusinessTTLDays, a.cfg.SecretKey)
	if err != nil {
		a.log.Error("telegram business выключен: не удалось открыть зашифрованное хранилище", "err", err)
		return nil
	}
	var profiles *businessmode.Store
	if a.cfg.BusinessMode {
		profiles, err = businessmode.Open(a.cfg.DataDir, a.cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("business mode: %w", err)
		}
	}
	var setup *businessmode.Setup
	if profiles != nil {
		setup, err = businessmode.OpenSetup(a.cfg.DataDir, a.cfg.SecretKey, profiles)
		if err != nil {
			return fmt.Errorf("business setup: %w", err)
		}
	}
	a.business = &businessManager{a: a, tg: r.tg, store: store, profiles: profiles, setup: setup, timer: map[int64]*time.Timer{}}
	if profiles != nil {
		if err := a.business.initCompanyAltegio(); err != nil {
			return fmt.Errorf("business Altegio: %w", err)
		}
		a.business.booking, err = businessmode.OpenBookingFlow(a.cfg.DataDir, a.cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("business booking: %w", err)
		}
		a.business.reports, err = businessmode.OpenReports(a.cfg.DataDir, a.cfg.SecretKey, profiles)
		if err != nil {
			return fmt.Errorf("business reports: %w", err)
		}
		a.business.handoff, err = newCompanyHandoff(a.business, profiles)
		if err != nil {
			return fmt.Errorf("business handoff: %w", err)
		}
	}
	if profiles != nil {
		a.business.deletion = newCompanyDeletion(a.business)
	}
	if a.business.reports != nil {
		a.business.deletion.withActive(func() { a.business.companyReports(ctx, a.business.reports, time.Now()) })
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if a.business.reports != nil {
					a.business.deletion.withActive(func() { a.business.companyReports(ctx, a.business.reports, time.Now()) })
				}
				if err := store.Cleanup(); err != nil {
					a.log.Warn("telegram business: TTL cleanup", "err", err)
				}
				for _, owner := range store.DueAway() {
					a.business.flush(ctx, owner)
				}
			}
		}
	}()
	return nil
}

func (m *businessManager) connection(c *telegram.BusinessConnection) {
	if c == nil {
		return
	}
	err := m.store.UpsertConnection(business.Connection{ID: c.ID, UserID: c.UserID, UserChatID: c.UserChatID, CanReply: c.CanReply, Enabled: c.Enabled, CreatedAt: c.CreatedAt})
	if err != nil {
		m.a.log.Warn("telegram business: save connection", "connection", c.ID, "owner", c.UserID, "err", err)
		return
	}
	m.a.log.Info("telegram business: connection updated", "connection", c.ID, "owner", c.UserID, "enabled", c.Enabled, "can_reply", c.CanReply)
}

func (m *businessManager) incoming(ctx context.Context, msg telegram.Message) {
	if len(msg.BusinessDeletedIDs) > 0 {
		if err := m.store.DeleteMessages(msg.BusinessConnectionID, msg.ChatID, msg.BusinessDeletedIDs); err != nil {
			m.a.log.Warn("telegram business: delete messages", "connection", msg.BusinessConnectionID, "chat", msg.ChatID, "count", len(msg.BusinessDeletedIDs), "err", err)
		}
		return
	}
	conn, ok := m.store.Connection(msg.BusinessConnectionID)
	if !ok || !conn.Enabled || msg.ChatID == 0 || strings.TrimSpace(msg.Text) == "" {
		return
	}
	if m.store.Excluded(conn.UserID, msg.ChatID) {
		m.a.log.Info("telegram business: excluded chat ignored", "connection", conn.ID, "chat", msg.ChatID)
		return
	}
	outgoing := msg.UserID == conn.UserID
	if m.a.cfg.BusinessMode && m.profiles != nil {
		profile, exists := m.profiles.Get(conn.UserID, conn.ID)
		if !exists {
			if !outgoing {
				m.companyIncoming(ctx, conn, msg)
			}
			return
		}
		if profile.Disabled {
			return
		}
	}
	if !outgoing && m.altegio != nil && m.altegio.customerText(ctx, conn, msg) {
		return
	}
	name := strings.TrimSpace(firstNonEmpty(msg.FirstName, msg.Username))
	if err := m.store.PutMessage(business.Message{ID: msg.MessageID, ConnectionID: conn.ID, ChatID: msg.ChatID, SenderID: msg.UserID, SenderName: name, Text: msg.Text, Outgoing: outgoing, At: msg.Date}); err != nil {
		m.a.log.Warn("telegram business: save message", "connection", conn.ID, "chat", msg.ChatID, "message", msg.MessageID, "err", err)
		return
	}
	if outgoing {
		if m.handoff != nil {
			m.handoff.ownerText(conn, msg)
		}
		return
	}
	if m.a.cfg.BusinessMode {
		m.companyIncoming(ctx, conn, msg)
		return
	}
	history := m.store.History(conn.ID, msg.ChatID, 10)
	draftText, err := m.a.agent.DraftBusinessReply(ctx, fmt.Sprintf("tg:%d", conn.UserID), history)
	if err != nil {
		m.a.log.Warn("telegram business: draft", "connection", conn.ID, "chat", msg.ChatID, "err", err)
		return
	}
	draft, err := m.store.SaveDraft(business.Draft{OwnerID: conn.UserID, ConnectionID: conn.ID, ChatID: msg.ChatID, PeerName: name, Text: draftText, CanReply: conn.CanReply})
	if err != nil {
		m.a.log.Warn("telegram business: save draft", "connection", conn.ID, "chat", msg.ChatID, "err", err)
		return
	}
	m.a.log.Info("telegram business: draft ready", "connection", conn.ID, "chat", msg.ChatID, "draft", draft.ID, "edited", msg.BusinessEdited)
	if _, away := m.store.AwayUntil(conn.UserID); !away {
		m.schedule(ctx, conn.UserID)
	}
}

func (m *businessManager) schedule(ctx context.Context, ownerID int64) {
	m.mu.Lock()
	if old := m.timer[ownerID]; old != nil {
		old.Stop()
	}
	m.timer[ownerID] = time.AfterFunc(businessSummaryDelay, func() { m.flush(ctx, ownerID) })
	m.mu.Unlock()
}

func (m *businessManager) flush(ctx context.Context, ownerID int64) {
	drafts := m.store.PendingDrafts(ownerID, true)
	if len(drafts) == 0 {
		return
	}
	chatID, ok := m.store.OwnerChat(ownerID)
	if !ok {
		return
	}
	if err := m.tg.Send(ctx, chatID, businessSummary(drafts)); err != nil {
		m.a.log.Warn("telegram business: send summary", "owner", ownerID, "count", len(drafts), "err", err)
		return
	}
	var presented []string
	for _, d := range drafts {
		if err := m.sendDraftCard(ctx, chatID, d); err != nil {
			m.a.log.Warn("telegram business: send draft card", "owner", ownerID, "draft", d.ID, "err", err)
			continue
		}
		presented = append(presented, d.ID)
	}
	if err := m.store.MarkPresented(presented); err != nil {
		m.a.log.Warn("telegram business: mark presented", "owner", ownerID, "err", err)
	}
}

func businessSummary(drafts []business.Draft) string {
	people := map[int64]bool{}
	for _, d := range drafts {
		people[d.ChatID] = true
	}
	n := len(people)
	if n == 1 {
		return "Тебе написал 1 человек. Подготовил черновик:"
	}
	word := "человек"
	if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
		word = "человека"
	}
	return fmt.Sprintf("Тебе написали %d %s. Подготовил черновики:", n, word)
}

func (m *businessManager) sendDraftCard(ctx context.Context, ownerChat int64, d business.Draft) error {
	lang := m.a.userLang(fmt.Sprintf("tg:%d", ownerChat))
	name := strings.TrimSpace(d.PeerName)
	if name == "" {
		name = i18n.T(lang, "business.peer_fallback_name")
	}
	first := telegram.InlineButton{Text: i18n.T(lang, "business.btn_send"), Data: "biz:send:" + d.ID}
	if !d.CanReply {
		first = telegram.InlineButton{Text: i18n.T(lang, "business.btn_copy"), Data: "biz:copy:" + d.ID}
	}
	return m.tg.SendCard(ctx, ownerChat, i18n.T(lang, "business.draft_card", name, d.Text), [][]telegram.InlineButton{{first}, {{Text: i18n.T(lang, "business.btn_edit"), Data: "biz:edit:" + d.ID}, {Text: i18n.T(lang, "business.btn_skip"), Data: "biz:skip:" + d.ID}}})
}

func (m *businessManager) callback(ctx context.Context, msg telegram.Message) bool {
	parts := strings.Split(msg.CallbackData, ":")
	if len(parts) != 3 || parts[0] != "biz" || msg.UserID == 0 {
		return false
	}
	lang := m.a.userLang(fmt.Sprintf("tg:%d", msg.UserID))
	action, id := parts[1], parts[2]
	switch action {
	case "send":
		if err := m.sendDraft(ctx, msg.UserID, id); err != nil {
			m.a.log.Warn("telegram business: confirmed send failed", "owner", msg.UserID, "draft", id, "err", err)
			_ = m.tg.AnswerCallbackAlert(ctx, msg.CallbackID, i18n.T(lang, "business.send_failed_draft_kept"))
			return true
		}
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.sent"))
	case "copy":
		d, ok := m.store.Draft(id)
		if !ok || d.OwnerID != msg.UserID {
			_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.draft_expired"))
			return true
		}
		if err := m.tg.Send(ctx, msg.ChatID, d.Text); err == nil {
			_ = m.store.SetDraftStatus(id, business.StatusSent)
			_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.text_as_separate_message"))
		}
	case "edit":
		if err := m.store.SetEditing(msg.UserID, id); err != nil {
			_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.draft_expired"))
			return true
		}
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.send_new_text"))
		_ = m.tg.Send(ctx, msg.ChatID, i18n.T(lang, "business.ask_new_reply_text"))
	case "skip":
		d, ok := m.store.Draft(id)
		if !ok || d.OwnerID != msg.UserID || m.store.SetDraftStatus(id, business.StatusSkipped) != nil {
			_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.draft_expired"))
			return true
		}
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(lang, "business.skipped"))
	default:
		return false
	}
	return true
}

// ownerText consumes only explicit Business commands, leaving every other
// message on the usual Ziz path.
func (m *businessManager) ownerText(ctx context.Context, chatID, ownerID int64, text string) bool {
	if m.altegio != nil && chatID == ownerID {
		handled := false
		m.deletion.withActive(func() { handled = m.altegio.ownerText(ctx, chatID, ownerID, text) })
		if handled {
			return true
		}
	}
	if m.deletion != nil && m.deletion.ownerText(ctx, chatID, ownerID, text) {
		return true
	}
	if m.setup != nil && chatID == ownerID {
		handled := false
		m.deletion.withActive(func() { handled = m.companyOwnerText(ctx, chatID, ownerID, text) })
		if handled {
			return true
		}
	}
	if draft, ok := m.store.EditingDraft(ownerID); ok {
		updated, err := m.store.EditDraft(draft.ID, ownerID, text)
		if err == nil {
			_ = m.store.ClearEditing(ownerID)
			if err := m.sendDraftCard(ctx, chatID, updated); err == nil {
				_ = m.store.MarkPresented([]string{updated.ID})
			}
		}
		return true
	}
	// businessExcludeRE/parseAway/explicitBusinessYes match exact Russian
	// phrases only, deliberately — this flow is isolated from the model
	// (see businessManager's own doc comment), so there is no tool
	// fallback for another language the way my_data has one. Only the
	// responses below are translated.
	lang := m.a.userLang(fmt.Sprintf("tg:%d", ownerID))
	if match := businessExcludeRE.FindStringSubmatch(text); match != nil {
		name, ok, err := m.store.ExcludeByName(ownerID, match[1])
		if err != nil {
			return true
		}
		if ok {
			_ = m.tg.Send(ctx, chatID, i18n.T(lang, "business.excluded_chat", name))
		} else {
			_ = m.tg.Send(ctx, chatID, i18n.T(lang, "business.excluded_chat_not_found"))
		}
		return true
	}
	if until, ok := m.parseAway(text); ok {
		if err := m.store.SetAway(ownerID, until); err == nil {
			_ = m.tg.Send(ctx, chatID, i18n.T(lang, "business.away_set", until.In(m.a.cfg.Location).Format("15:04")))
		}
		return true
	}
	if explicitBusinessYes(text) {
		d, ok := m.store.LatestPending(ownerID)
		if !ok {
			return false
		}
		if err := m.sendDraft(ctx, ownerID, d.ID); err != nil {
			_ = m.tg.Send(ctx, chatID, i18n.T(lang, "business.send_failed_draft_kept_period"))
		} else {
			_ = m.tg.Send(ctx, chatID, i18n.T(lang, "business.sent_period"))
		}
		return true
	}
	return false
}

func (m *businessManager) sendDraft(ctx context.Context, ownerID int64, id string) error {
	d, err := m.store.ClaimDraft(id, ownerID)
	if err != nil {
		return err
	}
	target := d.ChatID
	if m.a.cfg.Outreach == "test" {
		if m.a.cfg.TGBusinessTestTo == "" {
			ownerChat, ok := m.store.OwnerChat(ownerID)
			if !ok {
				_ = m.store.SetDraftStatus(d.ID, business.StatusPending)
				return errors.New("не найден чат владельца для Telegram Business test-режима")
			}
			if err := m.tg.Send(ctx, ownerChat, i18n.T(m.companyOwnerLang(ownerID), "business_mode.test_message", d.Text)); err != nil {
				_ = m.store.SetDraftStatus(d.ID, business.StatusPending)
				return err
			}
			return m.store.SetDraftStatus(d.ID, business.StatusSent)
		}
		target, err = businessTestChat(m.a.cfg.TGBusinessTestTo)
		if err != nil {
			_ = m.store.SetDraftStatus(d.ID, business.StatusPending)
			return err
		}
	}
	if err = m.tg.SendBusinessMessage(ctx, target, d.ConnectionID, d.Text); err != nil {
		_ = m.store.SetDraftStatus(d.ID, business.StatusPending)
		return err
	}
	return m.store.SetDraftStatus(d.ID, business.StatusSent)
}

func businessTestChat(s string) (int64, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "tg:")
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("ZIZ_TG_BUSINESS_TEST_TO должен быть tg:<chat_id>")
	}
	return id, nil
}

func (m *businessManager) parseAway(text string) (time.Time, bool) {
	match := businessAwayRE.FindStringSubmatch(text)
	if match == nil {
		return time.Time{}, false
	}
	hour, _ := strconv.Atoi(match[1])
	minute, _ := strconv.Atoi(match[2])
	if hour > 23 || minute > 59 {
		return time.Time{}, false
	}
	now := m.a.now().In(m.a.cfg.Location)
	until := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !until.After(now) {
		until = until.AddDate(0, 0, 1)
	}
	return until, true
}

func explicitBusinessYes(text string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.Trim(text, "!."))) {
	case "да", "отправь", "отправить", "да, отправь":
		return true
	default:
		return false
	}
}
