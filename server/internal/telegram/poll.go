package telegram

import (
	"context"
	"errors"
	"iter"
	"strings"
	"time"
)

type tgUser struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	// LanguageCode is Telegram's IETF tag for the person's client language
	// (e.g. "en", "kk", "ru-RU") — only a hint for the very first contact,
	// before they've typed anything of their own (see
	// docs/tasks/52-i18n.md §3, internal/app/onboarding.go).
	LanguageCode string `json:"language_code"`
}

type tgChat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title,omitempty"`
}

type tgEntity struct {
	Type   string  `json:"type"`
	User   *tgUser `json:"user"`
	Offset int     `json:"offset"`
	Length int     `json:"length"`
}

type tgIncomingMessage struct {
	MessageID            int64      `json:"message_id"`
	Date                 int64      `json:"date"`
	Text                 string     `json:"text"`
	Entities             []tgEntity `json:"entities"`
	CaptionEntities      []tgEntity `json:"caption_entities"`
	BusinessConnectionID string     `json:"business_connection_id"`
	ReplyToMessage       *struct {
		MessageID int64  `json:"message_id"`
		Text      string `json:"text"`
		From      tgUser `json:"from"`
	} `json:"reply_to_message"`
	Location *struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"location"`
	Voice *struct {
		FileID   string `json:"file_id"`
		MIME     string `json:"mime_type"`
		Duration int    `json:"duration"`
	} `json:"voice"`
	Audio *struct {
		FileID   string `json:"file_id"`
		MIME     string `json:"mime_type"`
		Duration int    `json:"duration"`
	} `json:"audio"`
	Photo []struct {
		FileID string `json:"file_id"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"photo"`
	Document *struct {
		FileID   string `json:"file_id"`
		MIME     string `json:"mime_type"`
		FileName string `json:"file_name"`
	} `json:"document"`
	Caption string `json:"caption"`
	Chat    tgChat `json:"chat"`
	From    tgUser `json:"from"`
	// ForwardOrigin is present (any non-null object) exactly when Telegram
	// itself forwarded this message — the modern replacement for the old
	// forward_from/forward_from_chat fields (Bot API 7.0+). Its own shape is
	// unused; only presence matters.
	ForwardOrigin *struct{} `json:"forward_origin"`
}

type tgUpdate struct {
	UpdateID              int64              `json:"update_id"`
	Message               *tgIncomingMessage `json:"message"`
	BusinessMessage       *tgIncomingMessage `json:"business_message"`
	EditedBusinessMessage *tgIncomingMessage `json:"edited_business_message"`
	BusinessConnection    *struct {
		ID         string `json:"id"`
		User       tgUser `json:"user"`
		UserChatID int64  `json:"user_chat_id"`
		Date       int64  `json:"date"`
		CanReply   bool   `json:"can_reply"`
		Enabled    bool   `json:"is_enabled"`
	} `json:"business_connection"`
	DeletedBusinessMessages *struct {
		BusinessConnectionID string  `json:"business_connection_id"`
		Chat                 tgChat  `json:"chat"`
		MessageIDs           []int64 `json:"message_ids"`
	} `json:"deleted_business_messages"`
	MyChatMember *struct {
		Chat          tgChat `json:"chat"`
		NewChatMember struct {
			Status string `json:"status"`
		} `json:"new_chat_member"`
	} `json:"my_chat_member"`
	PollAnswer *struct {
		PollID    string `json:"poll_id"`
		User      tgUser `json:"user"`
		OptionIDs []int  `json:"option_ids"`
	} `json:"poll_answer"`
	Callback *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		Message struct {
			MessageID            int64  `json:"message_id"`
			BusinessConnectionID string `json:"business_connection_id"`
			Chat                 tgChat `json:"chat"`
		} `json:"message"`
		From tgUser `json:"from"`
	} `json:"callback_query"`
	WidgetQuery *struct {
		ID        string `json:"id"`
		MessageID int64  `json:"message_id"`
		Data      string `json:"data"`
		Chat      tgChat `json:"chat"`
		From      tgUser `json:"from"`
	} `json:"widget_query"`
}

// Poll yields incoming private text messages until ctx ends. Business updates
// are normalized too but app routes them through its isolated business store.
func (c *Client) Poll(ctx context.Context, since time.Time) iter.Seq[Message] {
	return func(yield func(Message) bool) {
		offset, backoff := int64(0), time.Second
		for ctx.Err() == nil {
			var updates []tgUpdate
			err := c.call(ctx, "getUpdates", map[string]any{
				"offset": offset, "timeout": 30,
				"allowed_updates": []string{"message", "callback_query", "my_chat_member", "poll", "poll_answer", "widget_query", "business_connection", "business_message", "edited_business_message", "deleted_business_messages"},
			}, &updates)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				wait := backoff
				var ae *apiError
				if errors.As(err, &ae) && ae.RetryAfter > 0 {
					wait = time.Duration(ae.RetryAfter) * time.Second
				}
				c.Log.Warn("telegram: getUpdates failed", "err", err, "retry_in", wait)
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
				backoff = min(backoff*2, 30*time.Second)
				continue
			}
			c.lastSuccessfulPoll.Store(time.Now().UnixNano())
			backoff = time.Second
			for _, u := range updates {
				offset = u.UpdateID + 1
				if c.yieldBusinessUpdate(u, since, yield) {
					continue
				}
				if u.MyChatMember != nil {
					if event, ok := groupMemberEvent(u, c.IncludeGroups); ok && !yield(event) {
						return
					}
					continue
				}
				if answer := u.PollAnswer; answer != nil {
					if c.IncludeGroups && !answer.User.IsBot && !yield(Message{UserID: answer.User.ID, Username: answer.User.Username, FirstName: answer.User.FirstName, Date: time.Now(), PollAnswer: &PollAnswer{PollID: answer.PollID, OptionIDs: answer.OptionIDs}}) {
						return
					}
					continue
				}
				if cb := u.Callback; cb != nil {
					group := cb.Message.Chat.Type == "group" || cb.Message.Chat.Type == "supergroup"
					if !cb.From.IsBot && (!group || c.IncludeGroups) && !yield(Message{BusinessConnectionID: cb.Message.BusinessConnectionID, ChatID: cb.Message.Chat.ID, MessageID: cb.Message.MessageID, UserID: cb.From.ID, ChatType: cb.Message.Chat.Type, Username: cb.From.Username, FirstName: cb.From.FirstName, Date: time.Now(), CallbackID: cb.ID, CallbackData: cb.Data}) {
						return
					}
					continue
				}
				if wq := u.WidgetQuery; wq != nil {
					if !wq.From.IsBot && !yield(Message{ChatID: wq.Chat.ID, UserID: wq.From.ID, ChatType: wq.Chat.Type, Username: wq.From.Username, FirstName: wq.From.FirstName, Date: time.Now(), WidgetQueryID: wq.ID, WidgetData: wq.Data, WidgetMessageID: wq.MessageID}) {
						return
					}
					continue
				}
				m := u.Message
				if m == nil || (m.Chat.Type != "private" && (!c.IncludeGroups || (m.Chat.Type != "group" && m.Chat.Type != "supergroup"))) || m.From.IsBot {
					continue
				}
				msg, ok := messageFromUpdate(m, since)
				if ok && !yield(msg) {
					return
				}
			}
		}
	}
}

// yieldBusinessUpdate reports whether the update was business-specific. It
// does not reject private chat types: Telegram Business chats are always
// private, and the app validates their connection before doing anything.
func (c *Client) yieldBusinessUpdate(u tgUpdate, since time.Time, yield func(Message) bool) bool {
	if x := u.BusinessConnection; x != nil {
		created := time.Now()
		if x.Date > 0 {
			created = time.Unix(x.Date, 0)
		}
		yield(Message{BusinessConnection: &BusinessConnection{ID: x.ID, UserID: x.User.ID, UserChatID: x.UserChatID, CanReply: x.CanReply, Enabled: x.Enabled, CreatedAt: created}, Date: created})
		return true
	}
	if x := u.DeletedBusinessMessages; x != nil {
		yield(Message{BusinessConnectionID: x.BusinessConnectionID, ChatID: x.Chat.ID, ChatType: x.Chat.Type, BusinessDeletedIDs: x.MessageIDs, Date: time.Now()})
		return true
	}
	for _, event := range []struct {
		message *tgIncomingMessage
		edited  bool
	}{{u.BusinessMessage, false}, {u.EditedBusinessMessage, true}} {
		if event.message == nil {
			continue
		}
		msg, ok := messageFromUpdate(event.message, since)
		if ok {
			msg.BusinessConnectionID, msg.BusinessEdited = event.message.BusinessConnectionID, event.edited
			yield(msg)
		}
		return true
	}
	return false
}

func messageFromUpdate(m *tgIncomingMessage, since time.Time) (Message, bool) {
	if m.Text == "" && m.Location == nil && m.Voice == nil && m.Audio == nil && len(m.Photo) == 0 && m.Document == nil {
		return Message{}, false
	}
	date := time.Unix(m.Date, 0)
	if date.Before(since) {
		return Message{}, false
	}
	msg := Message{ChatID: m.Chat.ID, MessageID: m.MessageID, UserID: m.From.ID, ChatType: m.Chat.Type, ChatTitle: m.Chat.Title, Username: m.From.Username, FirstName: m.From.FirstName, LanguageCode: m.From.LanguageCode, Text: m.Text, Forwarded: m.ForwardOrigin != nil, Date: date}
	if m.ReplyToMessage != nil {
		msg.ReplyText, msg.ReplyToID, msg.ReplyToBot = m.ReplyToMessage.Text, m.ReplyToMessage.MessageID, m.ReplyToMessage.From.IsBot
		msg.ReplyToUsername = m.ReplyToMessage.From.Username
		msg.ReplyAuthor = User{ID: m.ReplyToMessage.From.ID, FirstName: m.ReplyToMessage.From.FirstName, Username: m.ReplyToMessage.From.Username}
	}
	for _, entity := range append(m.Entities, m.CaptionEntities...) {
		if entity.Type == "text_mention" && entity.User != nil && entity.User.ID != 0 {
			msg.MentionedUsers = append(msg.MentionedUsers, User{ID: entity.User.ID, FirstName: entity.User.FirstName, Username: entity.User.Username})
		}
	}
	msg.MentionedUsernames = telegramMentionNames(m.Text, m.Entities)
	msg.MentionedUsernames = append(msg.MentionedUsernames, telegramMentionNames(m.Caption, m.CaptionEntities)...)
	switch {
	case m.Location != nil:
		msg.Location = &Location{Lat: m.Location.Latitude, Lon: m.Location.Longitude}
	case m.Voice != nil:
		msg.Voice = &Voice{FileID: m.Voice.FileID, MIME: m.Voice.MIME, Duration: time.Duration(m.Voice.Duration) * time.Second}
	case m.Audio != nil:
		msg.Voice = &Voice{FileID: m.Audio.FileID, MIME: m.Audio.MIME, Duration: time.Duration(m.Audio.Duration) * time.Second}
	case len(m.Photo) > 0:
		largest := m.Photo[len(m.Photo)-1]
		msg.Text = m.Caption
		msg.Photo = &Photo{FileID: largest.FileID, MIME: "image/jpeg", Caption: m.Caption}
	case m.Document != nil && strings.HasPrefix(m.Document.MIME, "image/"):
		msg.Text = m.Caption
		msg.Photo = &Photo{FileID: m.Document.FileID, MIME: m.Document.MIME, Caption: m.Caption}
	case m.Document != nil:
		msg.Text = m.Caption
		msg.Document = &Document{FileID: m.Document.FileID, MIME: m.Document.MIME, FileName: m.Document.FileName, Caption: m.Caption}
	}
	return msg, true
}

// groupMemberEvent never treats a role change as a departure.
func groupMemberEvent(u tgUpdate, includeGroups bool) (Message, bool) {
	c := u.MyChatMember
	if c == nil || !includeGroups || (c.Chat.Type != "group" && c.Chat.Type != "supergroup") {
		return Message{}, false
	}
	event := Message{ChatID: c.Chat.ID, ChatType: c.Chat.Type, Date: time.Now()}
	switch c.NewChatMember.Status {
	case "left", "kicked":
		event.GroupLeft = true
	case "member", "administrator":
		event.Joined = true
	default:
		return Message{}, false
	}
	return event, true
}
