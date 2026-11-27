package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/ticket"
)

// communityManager implements agent.CommunityActions (задача 53): it owns
// no Telegram logic itself beyond the one real Bot API call a community
// needs — createChatInviteLink, via r.tg — everything else is the plain
// internal/communities record plus the existing operator ticket queue for
// complaints.
type communityManager struct {
	a     *app
	store *communities.Store
	r     router
}

func newCommunityManager(a *app, store *communities.Store, r router) *communityManager {
	return &communityManager{a: a, store: store, r: r}
}

func (m *communityManager) Create(ctx context.Context, owner string, msg *group.Message, topic, city, title, description, rules string, public bool) (communities.Community, error) {
	if msg == nil || msg.GroupID == "" {
		return communities.Community{}, errors.New("[internal note — do not quote, reply in the user's language] this must be called from inside a Telegram group")
	}
	c, err := m.store.Create(owner, msg.GroupID, topic, city, title, description, rules, public)
	if err != nil {
		return communities.Community{}, err
	}
	if c.InviteLink != "" {
		return c, nil
	}
	link, err := m.tryInviteLink(ctx, msg.GroupID, title)
	if err != nil {
		// Not fatal: the agent tool already tells the person how to get a
		// link themselves when invite_link comes back empty.
		m.a.log.Warn("communities: create invite link", "group", msg.GroupID, "err", err)
		return c, nil
	}
	if updated, err := m.store.AttachInviteLink(msg.GroupID, link); err == nil {
		c = updated
	}
	return c, nil
}

// tryInviteLink only ever attempts a real Bot API call for a Telegram
// group — there is no equivalent for other channels in this MVP (see
// docs/architecture/communities.md).
func (m *communityManager) tryInviteLink(ctx context.Context, groupID, name string) (string, error) {
	if !strings.HasPrefix(groupID, "tgg:") {
		return "", errors.New("invite links are only available for Telegram groups")
	}
	if m.r.tg == nil {
		return "", errors.New("telegram is not connected")
	}
	chatID, err := telegramChatIDFromHandle(groupID)
	if err != nil {
		return "", err
	}
	return m.r.tg.CreateChatInviteLink(ctx, chatID, name)
}

func (m *communityManager) Find(_ context.Context, topic, city string) []communities.Community {
	return m.store.Find(topic, city)
}

func (m *communityManager) ByGroup(_ context.Context, groupID string) (communities.Community, bool) {
	return m.store.ByGroup(groupID)
}

// Report never passes a phone number or account to the operator — only what
// is already visible inside the community's own group (its title/topic/
// city) plus the complainant's reason.
func (m *communityManager) Report(_ context.Context, owner, communityID, reason string) error {
	c, err := m.store.Report(communityID, owner)
	if err != nil {
		return err
	}
	if m.a.tickets == nil {
		return errors.New("[internal note — do not quote, reply in the user's language] live operators aren't set up on the server")
	}
	_, err = m.a.tickets.Create(ticket.Ticket{
		Owner:   owner,
		Summary: fmt.Sprintf("Жалоба на сообщество «%s» (%s, %s)", c.Title, c.Topic, c.City),
		Context: reason,
	})
	return err
}
