package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

// groupManager is the single channel-neutral entry point for group traffic.
// It receives only messages that a channel has already normalized; ordinary
// chatter is discarded before it reaches the agent or persistent history.
type groupManager struct {
	a        *app
	d        *dispatcher
	store    *group.Store
	history  *grouphistory.Store
	mu       sync.Mutex
	channels map[string]group.Channel
	queues   map[string]chan group.Message
	last     map[string]time.Time // group + author, 5-second anti-flood gate
	smart    map[string]*smartState
	contexts map[string][]smartLine
	browsers map[string]group.Message
}

func newGroupManager(a *app, d *dispatcher) *groupManager {
	m := &groupManager{a: a, d: d, store: a.groups, channels: map[string]group.Channel{}, queues: map[string]chan group.Message{}, last: map[string]time.Time{}, browsers: map[string]group.Message{}}
	m.smartLoad()
	return m
}

func (m *groupManager) AddChannel(name string, channel group.Channel) {
	if channel == nil {
		return
	}
	m.mu.Lock()
	m.channels[name] = channel
	m.mu.Unlock()
}

func (m *groupManager) channel(name string) group.Channel {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.channels[name]
}

// Send implements the normal sender path for delayed group-owned work
// (reminders, task advance and business-call outcomes). There is no incoming
// message to quote in that case, so the channel posts in the same group.
func (m *groupManager) Send(ctx context.Context, handle, text string) error {
	channel := ""
	switch {
	case strings.HasPrefix(handle, "tgg:"):
		channel = "telegram"
	case strings.HasPrefix(handle, "wag:"):
		channel = "whatsapp"
	case strings.HasPrefix(handle, "img:"):
		channel = "imessage"
	default:
		return fmt.Errorf("not a group handle %q", handle)
	}
	ch := m.channel(channel)
	if ch == nil {
		return fmt.Errorf("group channel %q is not enabled", channel)
	}
	return m.reply(ctx, ch, group.Message{Channel: channel, GroupID: handle}, text, "")
}

func (m *groupManager) date() string { return m.a.now().In(m.a.cfg.Location).Format(time.DateOnly) }

func (m *groupManager) canReply(msg group.Message) bool {
	return m.store.AllowReply(msg.GroupID, m.date(), m.a.cfg.GroupMaxDay)
}

func (m *groupManager) reply(ctx context.Context, ch group.Channel, msg group.Message, text, replyTo string) error {
	if !m.canReply(msg) {
		return nil
	}
	if err := ch.Reply(ctx, msg, text, replyTo); err != nil {
		return err
	}
	if err := m.store.MarkReply(msg.GroupID, m.date()); err != nil {
		m.a.log.Warn("group: save reply cap", "err", err)
	}
	return nil
}

// Joined greets a group only when group mode is enabled. In test mode an
// unapproved group gets exactly one notice and Ziz immediately leaves.
func (m *groupManager) Joined(msg group.Message) {
	go m.handleJoined(msg)
}

func (m *groupManager) handleJoined(msg group.Message) {
	ch := m.channel(msg.Channel)
	if ch == nil {
		return
	}
	m.a.log.Info("group joined", "channel", msg.Channel, "group", msg.GroupID)
	if m.a.cfg.Groups == "test" && !m.a.cfg.GroupAllow[msg.GroupID] {
		m.warnAndLeave(ch, msg)
		return
	}
	if m.a.cfg.Groups != "off" {
		_ = m.reply(m.d.ctx, ch, msg, i18n.T(m.a.userLang(msg.GroupID), "group.greeting"), "")
	}
}

func (m *groupManager) warnAndLeave(ch group.Channel, msg group.Message) {
	first, err := m.store.MarkTestWarned(msg.GroupID)
	if err != nil {
		m.a.log.Warn("group: save test notice", "err", err)
	}
	if !first {
		return
	}
	_ = ch.Reply(m.d.ctx, msg, i18n.T(m.a.userLang(msg.GroupID), "group.test_mode_notice"), "")
	if err := ch.Leave(m.d.ctx, msg); err != nil {
		m.a.log.Warn("group: leave test group", "group", msg.GroupID, "err", err)
	}
}

// Incoming keeps all unaddressed content out of storage and model context.
// The sole exception is an active text-poll vote, which persists only the
// choice and author id needed to enforce "one latest vote per person".
func (m *groupManager) Incoming(msg group.Message) {
	if m.a.cfg.Groups == "off" || msg.GroupID == "" || msg.Author.ID == "" {
		return
	}
	ch := m.channel(msg.Channel)
	if ch == nil {
		return
	}
	if m.a.cfg.Groups == "test" && !m.a.cfg.GroupAllow[msg.GroupID] {
		go m.warnAndLeave(ch, msg)
		return
	}
	if m.captureHistory(ch, msg) {
		return
	}
	if poll, ok := m.store.Active(msg.GroupID); ok && poll.NativeID == "" {

		if option, ok := group.ParseTextVote(msg.Text, len(poll.Options)); ok {
			if m.a.meetup != nil && !m.a.meetup.acceptPollVote(poll, m.a.now()) {
				return
			}
			if _, err := m.store.Vote(poll.ID, msg.Author.ID, []int{option}); err != nil {
				m.a.log.Warn("group: record text vote", "err", err)
			} else if m.a.meetup != nil {
				if err := m.a.meetup.recordPollVote(poll, msg.Author.ID, []int{option}, m.a.now()); err != nil {
					m.a.log.Warn("meetup: record vote", "err", err)
				} else {
					m.a.meetup.recordPollName(poll, msg.Author.ID, msg.Author.Name)
				}
			}
			return
		}
	}
	// A clean "1"–"8" reply, or a да/нет reply to a confirm card, this
	// person was shown.
	if m.a.actions != nil {
		if act, err := m.a.actions.ResolveNumber(msg.GroupID, msg.GroupID, msg.Author.ID, msg.Text); err == nil {
			msg.Text, msg.AddressedToZiz = m.a.resolveAction(m.d.ctx, act), true
		} else if act, err := m.a.actions.ResolveWord(msg.GroupID, msg.GroupID, msg.Author.ID, msg.Text); err == nil {
			msg.Text, msg.AddressedToZiz = m.a.resolveAction(m.d.ctx, act), true
		}
	}
	key := msg.GroupID + "\x00" + msg.Author.ID
	now := m.a.now()
	m.mu.Lock()
	if previous := m.last[key]; (msg.AddressedToZiz || msg.ReplyToZiz) && !previous.IsZero() && now.Sub(previous) < 5*time.Second {
		m.mu.Unlock()
		return
	}
	if msg.AddressedToZiz || msg.ReplyToZiz {
		m.last[key] = now
	}
	q := m.queues[msg.GroupID]
	if q == nil {
		q = make(chan group.Message, 16)
		m.queues[msg.GroupID] = q
		go m.worker(q)
	}
	m.mu.Unlock()
	select {
	case q <- msg:
	default:
		m.a.log.Warn("group queue full", "group", msg.GroupID)
	}
}

func (m *groupManager) worker(q <-chan group.Message) {
	for {
		select {
		case <-m.d.ctx.Done():
			return
		case msg := <-q:
			ch := m.channel(msg.Channel)
			if ch == nil || !m.canReply(msg) {
				continue
			}
			if m.handleCollectionSelfReport(m.d.ctx, msg) {
				continue
			}
			allowed, smart := m.smartRoute(m.d.ctx, ch, msg)
			if !allowed {
				continue
			}
			if len(msg.Image) > 0 && m.a.photos != nil {
				m.a.photos.IncomingGroup(m.d.ctx, msg)
				continue
			}
			if m.a.photos != nil && m.a.photos.HandleGroup(m.d.ctx, msg) {
				continue
			}
			replies, err := m.a.agent.HandleGroup(m.d.ctx, msg)
			if err != nil {
				m.a.log.Error("group agent", "group", msg.GroupID, "err", err)
				replies = []string{"Секунду, у меня что-то подвисло 🙈 Напиши ещё раз чуть позже"}
			}
			for i, text := range replies {
				if i > 0 {
					time.Sleep(700 * time.Millisecond)
				}
				if err := m.reply(m.d.ctx, ch, msg, text, msg.ReplyTo); err != nil {
					m.a.log.Warn("group reply", "group", msg.GroupID, "err", err)
					break
				}
				if text != "" {
					m.smartAnswered(msg, smart)
				}
			}
		}
	}
}

func (m *groupManager) CreatePoll(ctx context.Context, msg group.Message, question string, options []string, multiple bool) (group.Poll, error) {
	ch := m.channel(msg.Channel)
	if ch == nil {
		return group.Poll{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] group channel %q not connected", msg.Channel)
	}
	nativeID := ""
	if ch.Capabilities().NativePolls {
		id, err := ch.CreatePoll(ctx, msg, question, options, multiple)
		if err != nil {
			return group.Poll{}, err
		}
		nativeID = id
	}
	poll, err := m.store.Create(msg.GroupID, msg.Channel, nativeID, question, options, multiple, m.a.now())
	if err != nil {
		return group.Poll{}, err
	}
	if !ch.Capabilities().NativePolls {
		lines := []string{question}
		for i, option := range options {
			lines = append(lines, fmt.Sprintf("%d) %s", i+1, option))
		}
		lines = append(lines, "Ответьте цифрой или «Ziz, 2».")
		if err := m.reply(ctx, ch, msg, strings.Join(lines, "\n"), msg.ReplyTo); err != nil {
			return group.Poll{}, err
		}
	}
	return poll, nil
}

func (m *groupManager) ClosePoll(ctx context.Context, msg group.Message, id string) (group.Result, error) {
	poll, ok := m.store.Get(id)
	if !ok || poll.GroupID != msg.GroupID {
		return group.Result{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] poll not found")
	}
	ch := m.channel(msg.Channel)
	if ch == nil {
		return group.Result{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] group channel not connected")
	}
	if poll.NativeID != "" {
		if err := ch.ClosePoll(ctx, msg, poll.NativeID); err != nil {
			return group.Result{}, err
		}
	}
	_, result, err := m.store.Close(id, m.a.now())
	return result, err
}

func (m *groupManager) NativeVote(channel, nativeID, author string, selections []int) {
	m.NativeVoteWithName(channel, nativeID, author, "", selections)
}

func (m *groupManager) NativeVoteWithName(channel, nativeID, author, name string, selections []int) {
	poll, ok := m.store.FindNative(channel, nativeID)
	if !ok {
		return
	}
	if m.a.meetup != nil && !m.a.meetup.acceptPollVote(poll, m.a.now()) {
		return
	}
	var err error
	if len(selections) == 0 {
		_, err = m.store.WithdrawVote(poll.ID, author)
	} else {
		_, err = m.store.Vote(poll.ID, author, selections)
	}
	if err != nil {
		m.a.log.Warn("group: record native vote", "err", err)
		return
	}
	if m.a.meetup != nil {
		if err := m.a.meetup.recordPollVote(poll, author, selections, m.a.now()); err != nil {
			m.a.log.Warn("meetup: record vote", "err", err)
		} else if len(selections) > 0 {
			m.a.meetup.recordPollName(poll, author, name)
		}
	}
}

// NativeVoteHashes maps WhatsApp's opaque SHA-256 option hashes to the poll
// options Ziz created. The original message text never enters this path.
func (m *groupManager) NativeVoteHashes(channel, nativeID, author string, optionHashes [][]byte) {
	poll, ok := m.store.FindNative(channel, nativeID)
	if !ok {
		return
	}
	if m.a.meetup != nil && !m.a.meetup.acceptPollVote(poll, m.a.now()) {
		return
	}
	var selections []int
	for _, selected := range optionHashes {
		for i, option := range poll.Options {
			hash := sha256.Sum256([]byte(option))
			if string(selected) == string(hash[:]) {
				selections = append(selections, i)
				break
			}
		}
	}
	if len(selections) == 0 {
		return
	}
	if _, err := m.store.Vote(poll.ID, author, selections); err != nil {
		m.a.log.Warn("group: record native hash vote", "err", err)
	} else if m.a.meetup != nil {
		if err := m.a.meetup.recordPollVote(poll, author, selections, m.a.now()); err != nil {
			m.a.log.Warn("meetup: record vote", "err", err)
		}
	}
}

// LinkBrowser remembers that a session was started by a group request. The
// browser itself belongs to the author (never the group), so a live link and
// payment stop are sent privately; the group only gets a short status note.
func (m *groupManager) LinkBrowser(msg group.Message, sessionID string) {
	m.mu.Lock()
	m.browsers[sessionID] = msg
	m.mu.Unlock()
}

func (m *groupManager) BrowserHandoff(ctx context.Context, sessionID string) bool {
	m.mu.Lock()
	msg, ok := m.browsers[sessionID]
	delete(m.browsers, sessionID)
	m.mu.Unlock()
	if !ok {
		return false
	}
	ch := m.channel(msg.Channel)
	if ch == nil {
		return false
	}
	name := strings.TrimSpace(msg.Author.Name)
	if name == "" {
		name = "автору запроса"
	}
	_ = m.reply(ctx, ch, msg, "Отправил живой вид и оплату "+name+" в личку.", "")
	return true
}

// DirectMessage keeps the detailed part of a catch-up out of the group. The
// model calls it only after the person who owns Author explicitly asked.
func (m *groupManager) DirectMessage(ctx context.Context, msg group.Message, author group.Author, text string) error {
	ch := m.channel(msg.Channel)
	if ch == nil {
		return fmt.Errorf("group channel %q is not enabled", msg.Channel)
	}
	return ch.DirectMessage(ctx, author, text)
}

// telegramGroupChannel adapts the Telegram Bot API without exposing Bot API
// details to groupManager.
type telegramGroupChannel struct{ client *telegram.Client }

func telegramChatID(msg group.Message) (int64, error) {
	return strconv.ParseInt(strings.TrimPrefix(msg.GroupID, "tgg:"), 10, 64)
}

func (c telegramGroupChannel) Reply(ctx context.Context, msg group.Message, text, replyTo string) error {
	id, err := telegramChatID(msg)
	if err != nil {
		return err
	}
	replyID, _ := strconv.ParseInt(replyTo, 10, 64)
	return c.client.Reply(ctx, id, replyID, text)
}
func (c telegramGroupChannel) DirectMessage(ctx context.Context, author group.Author, text string) error {
	id, err := strconv.ParseInt(strings.TrimPrefix(author.ID, "tg:"), 10, 64)
	if err != nil {
		return err
	}
	return c.client.Send(ctx, id, text)
}
func (c telegramGroupChannel) CreatePoll(ctx context.Context, msg group.Message, question string, options []string, multiple bool) (string, error) {
	id, err := telegramChatID(msg)
	if err != nil {
		return "", err
	}
	pollID, messageID, err := c.client.SendPoll(ctx, id, question, options, multiple)
	if err != nil {
		return "", err
	}
	return pollID + "|" + strconv.FormatInt(messageID, 10), nil
}
func (c telegramGroupChannel) ClosePoll(ctx context.Context, msg group.Message, nativeID string) error {
	id, err := telegramChatID(msg)
	if err != nil {
		return err
	}
	_, messageID, ok := strings.Cut(nativeID, "|")
	if !ok {
		return fmt.Errorf("telegram poll has no message id")
	}
	mid, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return err
	}
	return c.client.StopPoll(ctx, id, mid)
}
func (c telegramGroupChannel) Leave(ctx context.Context, msg group.Message) error {
	id, err := telegramChatID(msg)
	if err != nil {
		return err
	}
	return c.client.LeaveChat(ctx, id)
}
func (c telegramGroupChannel) Capabilities() group.Capabilities {
	return group.Capabilities{NativePolls: true, Mentions: true, Replies: true}
}

// iMessage group reading is deliberately separately gated until task 6's
// relay is deployed. iMessage has no native mentions or polls, so text polls
// and the start-of-message "Ziz," trigger are used instead.
type imessageGroupChannel struct{ bridge iMessageSender }

func (c imessageGroupChannel) Reply(ctx context.Context, msg group.Message, text, _ string) error {
	return c.bridge.SendGroup(ctx, strings.TrimPrefix(msg.GroupID, "img:"), text)
}
func (c imessageGroupChannel) DirectMessage(ctx context.Context, author group.Author, text string) error {
	return c.bridge.Send(ctx, author.ID, text)
}
func (imessageGroupChannel) CreatePoll(context.Context, group.Message, string, []string, bool) (string, error) {
	return "", errors.New("iMessage uses a text poll")
}
func (imessageGroupChannel) ClosePoll(context.Context, group.Message, string) error { return nil }
func (imessageGroupChannel) Leave(context.Context, group.Message) error {
	return errors.New("iMessage cannot leave a group automatically")
}
func (imessageGroupChannel) Capabilities() group.Capabilities { return group.Capabilities{} }

func imessageStartsWithZiz(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(text, "ziz,") || strings.HasPrefix(text, "ziz:") || strings.HasPrefix(text, "зиз,") || strings.HasPrefix(text, "зиз:")
}
