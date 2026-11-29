package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

type companyDeleteRequest struct {
	owner      int64
	connection string
	expiry     time.Time
}
type companyDeletion struct {
	manager  *businessManager
	gate     sync.RWMutex
	mu       sync.Mutex
	requests map[string]companyDeleteRequest
}

func newCompanyDeletion(m *businessManager) *companyDeletion {
	return &companyDeletion{manager: m, requests: map[string]companyDeleteRequest{}}
}

// withActive encloses a complete company operation, so deletion waits for any
// in-flight reply or booking before removing the data those operations use.
func (d *companyDeletion) withActive(fn func()) { d.gate.Lock(); defer d.gate.Unlock(); fn() }
func (d *companyDeletion) ownerText(ctx context.Context, chat, owner int64, text string) bool {
	command := strings.ToLower(strings.TrimSpace(strings.Trim(text, ".! ")))
	if command != "удали компанию" && command != "удалить компанию" {
		return false
	}
	if chat != owner || owner == 0 {
		return true
	}
	m := d.manager
	conn, ok := m.store.OwnerConnection(owner)
	if !ok {
		return true
	}
	p, ok := m.profiles.Get(owner, conn.ID)
	if !ok {
		_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.no_profile"))
		return true
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return true
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	d.mu.Lock()
	now := time.Now()
	for id, r := range d.requests {
		if !now.Before(r.expiry) || (r.owner == owner && r.connection == conn.ID) {
			delete(d.requests, id)
		}
	}
	d.requests[token] = companyDeleteRequest{owner: owner, connection: conn.ID, expiry: now.Add(10 * time.Minute)}
	d.mu.Unlock()
	_ = m.tg.SendCard(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.delete_prompt", p.Name), [][]telegram.InlineButton{{{Text: i18n.T(m.companyOwnerLang(owner), "business_mode.delete_button"), Data: "bd:" + token}}})
	return true
}
func (d *companyDeletion) callback(ctx context.Context, msg telegram.Message) {
	if msg.UserID == 0 || msg.ChatID != msg.UserID {
		return
	}
	token := strings.TrimPrefix(msg.CallbackData, "bd:")
	d.mu.Lock()
	r, ok := d.requests[token]
	if ok && r.owner == msg.UserID && time.Now().Before(r.expiry) {
		delete(d.requests, token)
	} else {
		ok = false
	}
	d.mu.Unlock()
	m := d.manager
	if !ok {
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.card_expired"))
		return
	}
	d.gate.Lock()
	err := d.remove(r.owner, r.connection)
	d.gate.Unlock()
	if err != nil {
		m.a.log.Warn("business mode: company deletion failed", "err", err)
		_ = m.tg.AnswerCallbackAlert(ctx, msg.CallbackID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.delete_failed"))
		return
	}
	_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.company_deleted"))
	_ = m.tg.Send(ctx, msg.ChatID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.company_data_deleted"))
}
func (d *companyDeletion) remove(owner int64, connection string) error {
	m := d.manager
	conn, ok := m.store.Connection(connection)
	if !ok || conn.UserID != owner {
		return errors.New("business connection unavailable")
	}
	p, ok := m.profiles.Get(owner, connection)
	if !ok {
		return errors.New("company unavailable")
	}
	// Registry is scoped by Altegio location; avoid deleting a different
	// company's records when two profiles point to the same location.
	if p.AltegioCompanyID != "" {
		for _, other := range m.profiles.Profiles() {
			if other.ConnectionID != connection && other.AltegioCompanyID == p.AltegioCompanyID {
				return errors.New("Altegio location shared by companies")
			}
		}
	}
	p.Disabled = true
	if err := m.profiles.Put(owner, p); err != nil {
		return err
	}
	if m.setup != nil {
		if err := m.setup.DeleteDraft(owner, connection); err != nil {
			return err
		}
	}
	if m.booking != nil {
		if err := m.booking.DeleteCompany(connection); err != nil {
			return err
		}
	}
	if m.handoff != nil {
		if err := m.handoff.store.DeleteCompany(owner, connection); err != nil {
			return err
		}
	}
	if m.reports != nil {
		if err := m.reports.DeleteCompany(owner, connection); err != nil {
			return err
		}
	}
	if m.altegio != nil {
		if err := m.altegio.setup.Cancel(owner); err != nil {
			return err
		}
		if err := m.altegio.flow.DeleteCompany(connection); err != nil {
			return err
		}
	}
	if p.AltegioCompanyID != "" && m.altegio != nil {
		if err := m.altegio.registry.DeleteLocation(p.AltegioCompanyID); err != nil {
			return err
		}
	} else if p.AltegioCompanyID != "" {
		registry, err := booking.OpenAltegioRegistry(m.a.cfg.DataDir, m.a.cfg.SecretKey)
		if err != nil {
			return err
		}
		if err = registry.DeleteLocation(p.AltegioCompanyID); err != nil {
			return err
		}
	}
	if err := m.store.DeleteCompanyMessages(owner, connection); err != nil {
		return err
	}
	return m.profiles.Delete(owner, connection)
}
