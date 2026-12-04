package app

import (
	"context"
	"github.com/rauan/ziz/internal/group"
	"time"
)

func (m *groupManager) processGroupMessage(ctx context.Context, msg group.Message) {
	ch := m.channel(msg.Channel)
	if ch == nil || !m.canReply(msg) {
		return
	}
	if m.handleCollectionStatus(ctx, msg) {
		return
	}
	if m.handleCollectionSelfReport(ctx, msg) {
		return
	}
	if m.a.orderFlow != nil && len(msg.Image) == 0 && m.a.orderFlow.chatMessage(ctx, msg.GroupID, msg.Author.ID, msg.Text, msg.AddressedToZiz || msg.ReplyToZiz) {
		return
	}
	allowed, smart := m.smartRoute(ctx, ch, msg)
	if !allowed {
		return
	}
	if len(msg.Image) > 0 && m.a.photos != nil {
		m.a.photos.IncomingGroup(ctx, msg)
		return
	}
	if m.a.photos != nil && m.a.photos.HandleGroup(ctx, msg) {
		return
	}
	replies, err := m.a.agent.HandleGroup(ctx, msg)
	if err != nil {
		m.a.log.Error("group agent", "group", msg.GroupID, "err", err)
		replies = []string{"Секунду, у меня что-то подвисло 🙈 Напиши ещё раз чуть позже"}
	}
	for i, text := range replies {
		if i > 0 {
			time.Sleep(700 * time.Millisecond)
		}
		if err := m.reply(ctx, ch, msg, text, msg.ReplyTo); err != nil {
			m.a.log.Warn("group reply", "group", msg.GroupID, "err", err)
			break
		}
		if text != "" {
			m.smartAnswered(msg, smart)
		}
	}
}
