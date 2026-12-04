package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/group"
)

type groupMentioner interface {
	MentionMembers(context.Context, group.Message, string, []group.Author) error
}

func (m *groupManager) startCollectionReminders(ctx context.Context, wg *sync.WaitGroup) {
	if m == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		m.sendDueCollectionReminders(ctx, m.a.now())
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				m.sendDueCollectionReminders(ctx, m.a.now())
			}
		}
	}()
}

func (m *groupManager) sendDueCollectionReminders(ctx context.Context, now time.Time) {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		m.a.log.Warn("group reminder timezone", "err", err)
		return
	}
	local := now.In(loc)
	if local.Hour() != 19 || local.Minute() != 0 {
		return
	}
	for _, c := range m.store.OpenCollections() {
		channel := ""
		switch {
		case strings.HasPrefix(c.GroupID, "tgg:"):
			channel = "telegram"
		case strings.HasPrefix(c.GroupID, "wag:"):
			channel = "whatsapp"
		default:
			continue
		}
		ch := m.channel(channel)
		sender, ok := ch.(groupMentioner)
		if !ok {
			continue
		}
		msg := group.Message{Channel: channel, GroupID: c.GroupID}
		if !m.canReply(msg) {
			continue
		}
		if roster, ok := ch.(interface {
			Members(context.Context, group.Message) ([]group.Author, bool, error)
		}); ok {
			members, complete, err := roster.Members(ctx, msg)
			if err == nil && complete {
				if _, err = m.store.SetCollectionMembers(c.GroupID, c.ID, c.CreatorID, members, true); err != nil {
					m.a.log.Warn("group reminder roster", "err", err)
					continue
				}
			} else if c.MembersComplete {
				continue
			}
		}
		reserved, users, err := m.store.ReserveScheduledReminder(c.GroupID, c.ID, now)
		if err != nil {
			m.a.log.Warn("group reminder reserve", "err", err)
			continue
		}
		if len(users) == 0 {
			continue
		}
		if err := sender.MentionMembers(ctx, msg, "Напоминание о сборе «"+reserved.Title+"»:", users); err != nil {
			m.a.log.Warn("group reminder send", "err", err)
			continue
		}
		if err := m.store.MarkReply(c.GroupID, m.date()); err != nil {
			m.a.log.Warn("group reminder reply cap", "err", err)
		}
	}
}

func (m *groupManager) stopCollectionReminders(ctx context.Context, ch group.Channel, msg group.Message) bool {
	text := strings.ToLower(msg.Text)
	if !msg.AddressedToZiz || !strings.Contains(text, "хватит напоминать") {
		return false
	}
	changed, err := m.store.DisableCollectionReminders(msg.GroupID, msg.Author.ID)
	reply := "Напоминания уже выключены."
	if changed {
		reply = "Хорошо, больше не напоминаю."
	}
	if err != nil {
		reply = "Выключить напоминания может создатель сбора."
	}
	_ = m.reply(ctx, ch, msg, reply, msg.ReplyTo)
	return true
}
