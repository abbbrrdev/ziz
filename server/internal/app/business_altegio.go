package app

import (
	"context"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

type companyAltegio struct {
	manager  *businessManager
	setup    *businessmode.AltegioSetup
	flow     *businessmode.AltegioFlow
	registry *booking.AltegioRegistry
}

// initCompanyAltegio is invoked once at startup, only for business mode.
// An absent partner token disables Altegio without affecting mock.
func (m *businessManager) initCompanyAltegio() error {
	registry, err := booking.OpenAltegioRegistry(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return err
	}
	setup, err := businessmode.OpenAltegioSetup(m.a.cfg.DataDir, m.a.cfg.SecretKey, m.profiles, m.a.cfg.AltegioPartnerToken, "", nil, loc)
	if err != nil {
		return err
	}
	factory := func(p businessmode.Profile) (booking.BookingProvider, error) {
		client, err := booking.NewAltegio("https://api.alteg.io/api/v1", p.AltegioCompanyID, m.a.cfg.AltegioPartnerToken, p.AltegioToken, nil, loc)
		if err != nil {
			return nil, err
		}
		client.SetRegistry(registry)
		return client, nil
	}
	flow, err := businessmode.OpenAltegioFlow(m.a.cfg.DataDir, m.a.cfg.SecretKey, factory, loc)
	if err != nil {
		return err
	}
	m.altegio = &companyAltegio{manager: m, setup: setup, flow: flow, registry: registry}
	return nil
}

// ownerText must run before the regular private dispatcher and history.
// Returns true for every message that may contain a requested credential.
func (a *companyAltegio) ownerText(ctx context.Context, chat, owner int64, text string) bool {
	if chat != owner || owner == 0 {
		return false
	}
	conn, ok := a.manager.store.OwnerConnection(owner)
	if !ok {
		if a.setup.PendingOwner(owner) {
			_ = a.setup.Cancel(owner)
			_ = a.manager.tg.Send(ctx, chat, i18n.T(a.manager.companyOwnerLang(owner), "business_flow.altegio_no_connection"))
			return true
		}
		return false
	}
	if strings.EqualFold(strings.TrimSpace(strings.Trim(text, ".! ")), "подключи altegio") {
		reply, err := a.setup.Begin(owner, conn.ID, a.manager.companyOwnerLang(owner))
		if err != nil {
			reply = i18n.T(a.manager.companyOwnerLang(owner), "business_flow.altegio_start_failed")
		}
		_ = a.manager.tg.Send(ctx, chat, reply)
		return true
	}
	if !a.setup.Active(owner, conn.ID) {
		if a.setup.PendingOwner(owner) {
			_ = a.setup.Cancel(owner)
			_ = a.manager.tg.Send(ctx, chat, i18n.T(a.manager.companyOwnerLang(owner), "business_flow.altegio_no_connection"))
			return true
		}
		return false
	}
	reply, nonce, ready, err := a.setup.Input(ctx, owner, conn.ID, text, a.manager.companyOwnerLang(owner))
	if err != nil {
		_ = a.manager.tg.Send(ctx, chat, i18n.T(a.manager.companyOwnerLang(owner), "business_flow.altegio_check_failed"))
		return true
	}
	if ready {
		_ = a.manager.tg.SendCard(ctx, chat, reply, [][]telegram.InlineButton{{{Text: i18n.T(a.manager.companyOwnerLang(owner), "business_flow.altegio_confirm"), Data: "as:" + nonce}}})
	} else {
		_ = a.manager.tg.Send(ctx, chat, reply)
	}
	return true
}
func (a *companyAltegio) ownerCallback(ctx context.Context, msg telegram.Message) {
	if msg.UserID == 0 || msg.ChatID != msg.UserID {
		return
	}
	conn, ok := a.manager.store.OwnerConnection(msg.UserID)
	if !ok {
		return
	}
	token := strings.TrimPrefix(msg.CallbackData, "as:")
	if err := a.setup.Confirm(msg.UserID, conn.ID, token); err != nil {
		_ = a.manager.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(a.manager.companyOwnerLang(msg.UserID), "business_flow.altegio_expired"))
		return
	}
	_ = a.manager.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(a.manager.companyOwnerLang(msg.UserID), "business_flow.altegio_connected"))
	_ = a.manager.tg.Send(ctx, msg.ChatID, i18n.T(a.manager.companyOwnerLang(msg.UserID), "business_flow.altegio_ready"))
}

// customerText must run before storing Business messages or model processing.
func (a *companyAltegio) customerText(ctx context.Context, conn business.Connection, msg telegram.Message) bool {
	p, ok := a.manager.profiles.Get(conn.UserID, conn.ID)
	if !ok || p.Provider != "altegio" || !a.flow.WaitingPhone(p, msg.ChatID, msg.UserID) {
		return false
	}
	card, err := a.flow.Phone(p, msg.ChatID, msg.UserID, msg.Text, msg.FirstName)
	if err != nil {
		a.transfer(ctx, conn, msg)
		return true
	}
	a.manager.sendCompanyBookingCard(ctx, conn, msg.ChatID, card)
	return true
}
func (a *companyAltegio) start(ctx context.Context, conn business.Connection, p businessmode.Profile, msg telegram.Message, intent string) bool {
	if p.Provider != "altegio" || intent == "" {
		return false
	}
	card, err := a.flow.Start(ctx, p, msg.ChatID, msg.UserID, intent, companyClientLang(msg))
	if err != nil {
		a.transfer(ctx, conn, msg)
		return true
	}
	a.manager.sendCompanyBookingCard(ctx, conn, msg.ChatID, card)
	return true
}
func (a *companyAltegio) callback(ctx context.Context, msg telegram.Message) {
	conn, ok := a.manager.store.Connection(msg.BusinessConnectionID)
	if !ok || !conn.Enabled || !conn.CanReply {
		return
	}
	p, ok := a.manager.profiles.Get(conn.UserID, conn.ID)
	if !ok || p.Disabled || p.Provider != "altegio" {
		return
	}
	if a.manager.handoff != nil && a.manager.handoff.preflight(ctx, conn, msg) {
		return
	}
	if a.manager.a.cfg.Outreach != "live" && a.flow.WouldMutate(p, conn.ID, msg.ChatID, msg.UserID, msg.CallbackData) {
		_ = a.manager.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(companyClientLang(msg), "business_flow.altegio_test"))
		a.transfer(ctx, conn, msg)
		return
	}
	kind := a.flow.ConfirmedAction(p, conn.ID, msg.ChatID, msg.UserID, msg.CallbackData)
	var card businessmode.BookingCard
	var err error
	run := func() error {
		card, err = a.flow.Tap(ctx, p, conn.ID, msg.ChatID, msg.UserID, msg.CallbackData)
		return err
	}
	if a.manager.handoff != nil {
		err = a.manager.handoff.send(conn, msg.ChatID, run)
	} else {
		err = run()
	}
	if err != nil {
		_ = a.manager.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(companyClientLang(msg), "business_flow.altegio_action_failed"))
		a.transfer(ctx, conn, msg)
		return
	}
	if kind != "" && a.manager.reports != nil {
		_ = a.manager.reports.Record(conn.UserID, conn.ID, msg.ChatID, kind, "", time.Now())
	}
	_ = a.manager.tg.AnswerCallback(ctx, msg.CallbackID, "")
	a.manager.sendCompanyBookingCard(ctx, conn, msg.ChatID, card)
}
func (a *companyAltegio) transfer(ctx context.Context, conn business.Connection, msg telegram.Message) {
	if a.manager.handoff != nil {
		a.manager.handoff.errorTransfer(ctx, conn, msg)
	}
}
