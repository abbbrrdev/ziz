package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

// companyHandoff serializes transitions and sends; it never shares data with
// personal conversations. Model calls can happen concurrently, but a reply
// is checked again immediately before it is sent.
type companyHandoff struct {
	manager *businessManager
	store   *businessmode.HandoffStore
	mu      sync.Mutex
}

func newCompanyHandoff(m *businessManager, profiles *businessmode.Store) (*companyHandoff, error) {
	s, err := businessmode.OpenHandoffs(m.a.cfg.DataDir, m.a.cfg.SecretKey, profiles)
	if err != nil {
		return nil, err
	}
	return &companyHandoff{manager: m, store: s}, nil
}

func requestsHuman(text string) bool { return businessmode.ExplicitHuman(text) }

// preflight handles explicit escalation and blocks any later model processing
// while the conversation belongs to a human. Errors fail closed.
func (h *companyHandoff) preflight(ctx context.Context, conn business.Connection, msg telegram.Message) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.store.State(conn.UserID, conn.ID, msg.ChatID)
	if err != nil || state.HandedOff {
		return true
	}
	if !requestsHuman(msg.Text) {
		return false
	}
	h.transferLocked(ctx, conn, msg)
	return true
}

// outcome should be called after classification and before any response.
// Low confidence escalates immediately; two consecutive unrecognized messages
// escalate, while a understood message clears the count.
func (h *companyHandoff) outcome(ctx context.Context, conn business.Connection, msg telegram.Message, understood, lowConfidence bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.store.State(conn.UserID, conn.ID, msg.ChatID)
	if err != nil || state.HandedOff {
		return true
	}
	if lowConfidence {
		h.transferLocked(ctx, conn, msg)
		return true
	}
	if understood {
		_, err = h.store.Understood(conn.UserID, conn.ID, msg.ChatID)
		return err != nil
	}
	state, err = h.store.Ununderstood(conn.UserID, conn.ID, msg.ChatID)
	if err != nil {
		return true
	}
	if state.HandedOff {
		h.notifyLocked(ctx, conn, msg)
		return true
	}
	return false
}
func (h *companyHandoff) transferLocked(ctx context.Context, conn business.Connection, msg telegram.Message) {
	if _, err := h.store.Handoff(conn.UserID, conn.ID, msg.ChatID); err != nil {
		return
	}
	h.notifyLocked(ctx, conn, msg)
}
func (h *companyHandoff) errorTransfer(ctx context.Context, conn business.Connection, msg telegram.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.store.Handoff(conn.UserID, conn.ID, msg.ChatID); err != nil {
		return
	}
	h.notifyTextLocked(ctx, conn, msg, i18n.T(companyClientLang(msg), "business_mode.api_error_handoff"))
}
func (h *companyHandoff) priceHandoff(ctx context.Context, conn business.Connection, msg telegram.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.store.Handoff(conn.UserID, conn.ID, msg.ChatID); err != nil {
		return
	}
	h.notifyTextLocked(ctx, conn, msg, i18n.T(companyClientLang(msg), "business_mode.price_handoff"))
}
func (h *companyHandoff) notifyLocked(ctx context.Context, conn business.Connection, msg telegram.Message) {
	h.notifyTextLocked(ctx, conn, msg, i18n.T(companyClientLang(msg), "business_mode.handoff_client"))
}
func (h *companyHandoff) notifyTextLocked(ctx context.Context, conn business.Connection, msg telegram.Message, reply string) {
	m := h.manager
	if m.reports != nil {
		_ = m.reports.Record(conn.UserID, conn.ID, msg.ChatID, "handoff", "", time.Now())
	}
	// Test mode never sends client-facing text to the actual customer.
	if m.a.cfg.Outreach == "test" {
		if m.a.cfg.TGBusinessTestTo == "" {
			_ = m.tg.Send(ctx, conn.UserChatID, i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.test_message", reply))
		} else if target, err := businessTestChat(m.a.cfg.TGBusinessTestTo); err == nil {
			_ = m.tg.SendBusinessMessage(ctx, target, conn.ID, reply)
		}
	} else if conn.CanReply {
		_ = m.tg.SendBusinessMessage(ctx, msg.ChatID, conn.ID, reply)
	}
	link := fmt.Sprintf("tg://user?id=%d", msg.UserID)
	_ = m.tg.SendCard(ctx, conn.UserChatID, i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.handoff_owner"), [][]telegram.InlineButton{{{Text: i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.open_chat"), URL: link}}})
}

// send guards the actual send against an intervening handoff. All client
// business-mode sends, including booking cards, must use this guard.
func (h *companyHandoff) send(conn business.Connection, chat int64, send func() error) error {
	return h.store.WithActive(conn.UserID, conn.ID, chat, send)
}

// ownerText only accepts a message authored by the connection owner inside
// the Business conversation being resumed, not text from its customer.
func (h *companyHandoff) ownerText(conn business.Connection, msg telegram.Message) bool {
	if msg.UserID != conn.UserID || msg.ChatID == 0 || !strings.EqualFold(strings.TrimSpace(strings.Trim(msg.Text, ".! ")), "отдай ziz") {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.store.State(conn.UserID, conn.ID, msg.ChatID)
	if err != nil || !state.HandedOff {
		return true
	}
	if _, err = h.store.Resume(conn.UserID, conn.ID, msg.ChatID); err != nil && !errors.Is(err, businessmode.ErrHandedOff) {
		h.manager.a.log.Warn("business mode: resume failed", "err", err)
	}
	return true
}
