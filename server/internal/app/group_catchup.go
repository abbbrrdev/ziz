package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
)

// captureHistory sits before the usual "addressed to Ziz" filter. It is the
// sole path that can retain ordinary group chat, and grouphistory refuses to
// write until someone explicitly enabled it in this same group.
func (m *groupManager) captureHistory(ch group.Channel, msg group.Message) bool {
	if m.history == nil {
		return false
	}
	if groupHistoryEnableCommand(msg.Text, msg.AddressedToZiz) {
		changed, err := m.history.Enable(msg.GroupID)
		if err != nil {
			m.a.log.Warn("group history: enable", "group", msg.GroupID, "err", err)
			_ = m.reply(m.d.ctx, ch, msg, "Не получилось включить сводки. Попробуйте ещё раз позже.", msg.ReplyTo)
			return true
		}
		if !changed {
			_ = m.reply(m.d.ctx, ch, msg, "Я уже помню этот чат для сводок. Выключить: «Ziz, забудь чат».", msg.ReplyTo)
			return true
		}
		notice := fmt.Sprintf("Я буду помнить переписку этого чата %d часов для сводок. Выключить: «Ziz, забудь чат».", m.historyHours())
		// A privacy notice must be delivered before collection starts. It is a
		// safety message, so it deliberately bypasses the ordinary reply cap.
		if err := ch.Reply(m.d.ctx, msg, notice, msg.ReplyTo); err != nil {
			_, _ = m.history.Disable(msg.GroupID)
			m.a.log.Warn("group history: announce", "group", msg.GroupID, "err", err)
			return true
		}
		if err := m.store.MarkReply(msg.GroupID, m.date()); err != nil {
			m.a.log.Warn("group history: save notice count", "group", msg.GroupID, "err", err)
		}
		return true
	}
	if groupHistoryForgetCommand(msg.Text, msg.AddressedToZiz) {
		changed, err := m.history.Disable(msg.GroupID)
		if err != nil {
			m.a.log.Warn("group history: forget", "group", msg.GroupID, "err", err)
			_ = m.reply(m.d.ctx, ch, msg, "Не получилось удалить историю. Попробуйте ещё раз позже.", msg.ReplyTo)
			return true
		}
		text := "Я не запоминал этот чат."
		if changed {
			text = "Забыл этот чат — история удалена."
		}
		_ = m.reply(m.d.ctx, ch, msg, text, msg.ReplyTo)
		return true
	}
	if _, err := m.history.Append(msg.GroupID, grouphistory.Entry{At: msg.At, AuthorID: msg.Author.ID, AuthorName: msg.Author.Name, Text: msg.Text}); err != nil {
		m.a.log.Warn("group history: append", "group", msg.GroupID, "err", err)
	}
	return false
}

func (m *groupManager) historyHours() int {
	if m.a.cfg.GroupHistoryHours < 1 {
		return 48
	}
	return m.a.cfg.GroupHistoryHours
}

func groupHistoryEnableCommand(text string, addressedToZiz bool) bool {
	text = normalizeGroupHistoryCommand(text)
	addressed := addressedToZiz || strings.HasPrefix(text, "ziz,") || strings.HasPrefix(text, "ziz:") || strings.HasPrefix(text, "зиз,") || strings.HasPrefix(text, "зиз:")
	return addressed && strings.Contains(text, "запоминай этот чат") && strings.Contains(text, "свод")
}

func groupHistoryForgetCommand(text string, addressedToZiz bool) bool {
	text = normalizeGroupHistoryCommand(text)
	addressed := addressedToZiz || strings.HasPrefix(text, "ziz,") || strings.HasPrefix(text, "ziz:") || strings.HasPrefix(text, "зиз,") || strings.HasPrefix(text, "зиз:")
	return addressed && strings.Contains(text, "забудь чат")
}

func normalizeGroupHistoryCommand(text string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), "ё", "е"))
}

// startGroupHistory removes expired ciphertext even while a group is quiet.
// Messages are also pruned on every append/read, so restarting is safe.
func (a *app) startGroupHistory(ctx context.Context, wg *sync.WaitGroup) {
	if a.groupHistory == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := a.groupHistory.Purge(); err != nil {
				a.log.Warn("group history: purge", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
