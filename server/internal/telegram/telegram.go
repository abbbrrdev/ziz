// Package telegram connects Ziz to a Telegram bot via the Bot API
// (long polling — no public URL or webhook needed, works from any server).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/render"
)

const maxText = 4096 // Telegram limit per message

type Client struct {
	Token         string
	BaseURL       string
	HTTP          *http.Client
	Log           *slog.Logger
	IncludeGroups bool // only operator-mode callers opt in; private chat remains the default
}

func New(token string, log *slog.Logger) *Client {
	return &Client{
		Token: token, BaseURL: "https://api.telegram.org", Log: log,
		HTTP: &http.Client{Timeout: 60 * time.Second}, // > long-poll timeout
	}
}

// Message is one incoming text message from a private chat.
type Message struct {
	ChatID       int64
	MessageID    int64
	UserID       int64
	ChatType     string
	Username     string // without "@", may be empty
	FirstName    string
	Text         string
	ReplyText    string // text of replied-to message, for operator ticket routing
	ReplyToID    int64
	ReplyToBot   bool
	CallbackID   string
	CallbackData string
	// WidgetQueryID/WidgetData/WidgetMessageID are set for a widget_query
	// update — a tap inside a live Widget (see SendWidget). WidgetData is the
	// opaque 1–64 byte payload the widget's own JS sent via TelegramWidget.request.
	WidgetQueryID   string
	WidgetData      string
	WidgetMessageID int64
	Date            time.Time
	// Location is set when the person shared a geo point (text is empty then).
	Location *Location
	// Voice is set for a voice note or an uploaded audio file (text is empty then).
	Voice *Voice
	// Photo is set for an incoming Telegram photo or image document. Its bytes
	// are fetched only after the app has accepted the sender/group message.
	Photo *Photo
	// Document is a non-image upload. It remains metadata-only until a feature
	// that explicitly supports it accepts both the sender and the MIME type.
	Document *Document
	// Joined is delivered for my_chat_member updates when this bot is added to
	// a group. It has no ordinary text message.
	Joined bool
	// PollAnswer is delivered for a non-anonymous poll created by Ziz.
	PollAnswer *PollAnswer
}

type PollAnswer struct {
	PollID    string
	OptionIDs []int
}

type Location struct {
	Lat, Lon float64
}

// Voice is a voice note (message.voice) or audio file (message.audio),
// not yet downloaded.
type Voice struct {
	FileID   string
	MIME     string
	Duration time.Duration
}

type Photo struct {
	FileID  string
	MIME    string
	Caption string
}

// Document is a non-image Telegram upload, not yet downloaded.
type Document struct {
	FileID   string
	MIME     string
	FileName string
	Caption  string
}

type apiError struct {
	Code       int
	Desc       string
	RetryAfter int
}

// SendInline sends a compact one-button keyboard used only by the trusted
// operator group. Callback data is opaque application state, never user text.
func (c *Client) SendInline(ctx context.Context, chatID int64, text, label, data string) error {
	return c.sendText(ctx, chatID, text, 0, map[string]any{"inline_keyboard": [][]map[string]string{{{"text": label, "callback_data": data}}}})
}
func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

// AnswerCallbackAlert shows a blocking popup instead of a toast — used when a
// button press is rejected (e.g. someone other than the author of a card).
func (c *Client) AnswerCallbackAlert(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text, "show_alert": true}, nil)
}

// InlineButton is one button of a card's keyboard. URL is opened by Telegram
// itself; otherwise Data is delivered back as CallbackData.
type InlineButton struct {
	Text string
	URL  string
	Data string
}

func inlineKeyboard(rows [][]InlineButton) map[string]any {
	keyboard := make([][]map[string]string, len(rows))
	for i, row := range rows {
		buttons := make([]map[string]string, len(row))
		for j, b := range row {
			if b.URL != "" {
				buttons[j] = map[string]string{"text": b.Text, "url": b.URL}
			} else {
				buttons[j] = map[string]string{"text": b.Text, "callback_data": b.Data}
			}
		}
		keyboard[i] = buttons
	}
	return map[string]any{"inline_keyboard": keyboard}
}

// SendCard delivers Markdown with a multi-row inline keyboard — a card with
// choices (show_options). Each row is independent so a "Выбрать N" callback
// button can sit next to an optional "🎟 Билеты" URL button.
func (c *Client) SendCard(ctx context.Context, chatID int64, markdown string, rows [][]InlineButton) error {
	return c.sendText(ctx, chatID, markdown, 0, inlineKeyboard(rows))
}

// SendCardPhoto delivers a card whose one item has a public image: a photo
// (fetched by Telegram itself from the URL) with a Markdown caption and the
// same keyboard as SendCard. The caption is capped at Telegram's 1024-byte limit.
func (c *Client) SendCardPhoto(ctx context.Context, chatID int64, imageURL, markdown string, rows [][]InlineButton) error {
	caption := markdown
	if r := []rune(caption); len(r) > 1000 {
		caption = string(r[:1000]) + "…"
	}
	params := map[string]any{"chat_id": chatID, "photo": imageURL, "caption": render.Telegram(caption), "parse_mode": "HTML"}
	if rows != nil {
		params["reply_markup"] = inlineKeyboard(rows)
	}
	err := c.callWithRetry(ctx, "sendPhoto", params, nil)
	if isParseError(err) {
		params["caption"] = render.Plain(caption)
		delete(params, "parse_mode")
		err = c.callWithRetry(ctx, "sendPhoto", params, nil)
	}
	return err
}

// SendWidget delivers a live Telegram Widget (Bot API 10.4): a self-contained
// HTML document the client renders inline, see core.telegram.org/bots/widgets.
// html/chatData/publicData must already satisfy Telegram's size limits
// (internal/widget checks this before ever calling SendWidget) — this method
// does not re-validate them. allowQueries lets the widget's own JS call
// TelegramWidget.request, which later arrives here as a widget_query update.
func (c *Client) SendWidget(ctx context.Context, chatID int64, html string, width, height int, chatData, publicData string, allowQueries bool) (messageID int64, err error) {
	params := map[string]any{"chat_id": chatID, "html": html}
	if width > 0 {
		params["width"] = width
	}
	if height > 0 {
		params["height"] = height
	}
	if chatData != "" {
		params["chat_data"] = chatData
	}
	if publicData != "" {
		params["public_data"] = publicData
	}
	if allowQueries {
		params["allow_queries"] = true
	}
	var out struct {
		MessageID int64 `json:"message_id"`
	}
	err = c.call(ctx, "sendWidget", params, &out)
	return out.MessageID, err
}

// EditWidgetData updates a live widget's state in place (editMessageWidgetData)
// without resending its HTML — Telegram forbids changing the HTML after send.
// The widget's own JS picks up chat_data via the chatDataChanged event.
func (c *Client) EditWidgetData(ctx context.Context, chatID, messageID int64, chatData, publicData string) error {
	params := map[string]any{"chat_id": chatID, "message_id": messageID}
	if chatData != "" {
		params["chat_data"] = chatData
	}
	if publicData != "" {
		params["public_data"] = publicData
	}
	return c.call(ctx, "editMessageWidgetData", params, nil)
}

// AnswerWidgetQuery must be called within 15s of every widget_query, even on
// rejection (expired/forbidden) — Telegram shows the widget as stuck otherwise.
// data is optional feedback the widget's own JS receives back from request().
func (c *Client) AnswerWidgetQuery(ctx context.Context, widgetQueryID, data string) error {
	params := map[string]any{"widget_query_id": widgetQueryID}
	if data != "" {
		params["data"] = data
	}
	return c.call(ctx, "answerWidgetQuery", params, nil)
}

// Reply sends text as a reply to a concrete group message.
func (c *Client) Reply(ctx context.Context, chatID, replyTo int64, text string) error {
	return c.sendText(ctx, chatID, text, replyTo, nil)
}

// SendPoll creates a non-anonymous native poll. The returned values are the
// provider poll id (for poll_answer callbacks) and message id (for stopPoll).
func (c *Client) SendPoll(ctx context.Context, chatID int64, question string, options []string, multiple bool) (pollID string, messageID int64, err error) {
	var out struct {
		MessageID int64 `json:"message_id"`
		Poll      struct {
			ID string `json:"id"`
		} `json:"poll"`
	}
	plainOptions := make([]string, len(options))
	for i, option := range options {
		plainOptions[i] = render.Plain(option)
	}
	err = c.call(ctx, "sendPoll", map[string]any{"chat_id": chatID, "question": render.Plain(question), "options": plainOptions, "is_anonymous": false, "allows_multiple_answers": multiple}, &out)
	return out.Poll.ID, out.MessageID, err
}

func (c *Client) StopPoll(ctx context.Context, chatID, messageID int64) error {
	return c.call(ctx, "stopPoll", map[string]any{"chat_id": chatID, "message_id": messageID}, nil)
}

func (c *Client) LeaveChat(ctx context.Context, chatID int64) error {
	return c.call(ctx, "leaveChat", map[string]any{"chat_id": chatID}, nil)
}

func (e *apiError) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Desc) }

func (c *Client) call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/%s", c.BaseURL, c.Token, method), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("telegram: HTTP %d: decode: %w", resp.StatusCode, err)
	}
	if !env.OK {
		return &apiError{Code: env.ErrorCode, Desc: env.Description, RetryAfter: env.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// Me returns the bot's @username (also a quick token check).
func (c *Client) Me(ctx context.Context) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	err := c.call(ctx, "getMe", struct{}{}, &u)
	return u.Username, err
}

// Poll yields incoming private text messages until ctx ends.
// Messages sent before `since` (e.g. while Ziz was offline for a long time) are skipped.
func (c *Client) Poll(ctx context.Context, since time.Time) iter.Seq[Message] {
	return func(yield func(Message) bool) {
		offset := int64(0)
		backoff := time.Second
		for ctx.Err() == nil {
			var updates []struct {
				UpdateID int64 `json:"update_id"`
				Message  *struct {
					MessageID      int64  `json:"message_id"`
					Date           int64  `json:"date"`
					Text           string `json:"text"`
					ReplyToMessage *struct {
						MessageID int64  `json:"message_id"`
						Text      string `json:"text"`
						From      struct {
							IsBot bool `json:"is_bot"`
						} `json:"from"`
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
					Chat    struct {
						ID   int64  `json:"id"`
						Type string `json:"type"`
					} `json:"chat"`
					From struct {
						ID        int64  `json:"id"`
						IsBot     bool   `json:"is_bot"`
						Username  string `json:"username"`
						FirstName string `json:"first_name"`
					} `json:"from"`
				} `json:"message"`
				MyChatMember *struct {
					Chat struct {
						ID   int64  `json:"id"`
						Type string `json:"type"`
					} `json:"chat"`
					NewChatMember struct {
						Status string `json:"status"`
					} `json:"new_chat_member"`
				} `json:"my_chat_member"`
				PollAnswer *struct {
					PollID string `json:"poll_id"`
					User   struct {
						ID        int64  `json:"id"`
						IsBot     bool   `json:"is_bot"`
						Username  string `json:"username"`
						FirstName string `json:"first_name"`
					} `json:"user"`
					OptionIDs []int `json:"option_ids"`
				} `json:"poll_answer"`
				Callback *struct {
					ID      string `json:"id"`
					Data    string `json:"data"`
					Message struct {
						Chat struct {
							ID   int64  `json:"id"`
							Type string `json:"type"`
						} `json:"chat"`
					} `json:"message"`
					From struct {
						ID        int64  `json:"id"`
						IsBot     bool   `json:"is_bot"`
						Username  string `json:"username"`
						FirstName string `json:"first_name"`
					} `json:"from"`
				} `json:"callback_query"`
				// WidgetQuery is a tap inside a live Widget (TelegramWidget.request
				// in the widget's own JS). shared_widget_query is not handled: Ziz
				// never sends is_shared widgets.
				WidgetQuery *struct {
					ID        string `json:"id"`
					MessageID int64  `json:"message_id"`
					Data      string `json:"data"`
					Chat      struct {
						ID   int64  `json:"id"`
						Type string `json:"type"`
					} `json:"chat"`
					From struct {
						ID        int64  `json:"id"`
						IsBot     bool   `json:"is_bot"`
						Username  string `json:"username"`
						FirstName string `json:"first_name"`
					} `json:"from"`
				} `json:"widget_query"`
			}
			err := c.call(ctx, "getUpdates", map[string]any{
				"offset": offset, "timeout": 30, "allowed_updates": []string{"message", "callback_query", "my_chat_member", "poll", "poll_answer", "widget_query"},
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
			backoff = time.Second

			for _, u := range updates {
				offset = u.UpdateID + 1 // confirms this update on the next call
				if joined := u.MyChatMember; joined != nil {
					if c.IncludeGroups && (joined.Chat.Type == "group" || joined.Chat.Type == "supergroup") && (joined.NewChatMember.Status == "member" || joined.NewChatMember.Status == "administrator") {
						if !yield(Message{ChatID: joined.Chat.ID, ChatType: joined.Chat.Type, Joined: true, Date: time.Now()}) {
							return
						}
					}
					continue
				}
				if answer := u.PollAnswer; answer != nil {
					if c.IncludeGroups && !answer.User.IsBot {
						if !yield(Message{UserID: answer.User.ID, Username: answer.User.Username, FirstName: answer.User.FirstName, Date: time.Now(), PollAnswer: &PollAnswer{PollID: answer.PollID, OptionIDs: answer.OptionIDs}}) {
							return
						}
					}
					continue
				}
				if cb := u.Callback; cb != nil {
					isGroup := cb.Message.Chat.Type == "group" || cb.Message.Chat.Type == "supergroup"
					if cb.From.IsBot || (isGroup && !c.IncludeGroups) {
						continue
					}
					if !yield(Message{ChatID: cb.Message.Chat.ID, UserID: cb.From.ID, ChatType: cb.Message.Chat.Type, Username: cb.From.Username, FirstName: cb.From.FirstName, Date: time.Now(), CallbackID: cb.ID, CallbackData: cb.Data}) {
						return
					}
					continue
				}
				if wq := u.WidgetQuery; wq != nil {
					if wq.From.IsBot {
						continue
					}
					if !yield(Message{ChatID: wq.Chat.ID, UserID: wq.From.ID, ChatType: wq.Chat.Type, Username: wq.From.Username, FirstName: wq.From.FirstName, Date: time.Now(), WidgetQueryID: wq.ID, WidgetData: wq.Data, WidgetMessageID: wq.MessageID}) {
						return
					}
					continue
				}
				m := u.Message
				if m == nil || (m.Chat.Type != "private" && (!c.IncludeGroups || (m.Chat.Type != "group" && m.Chat.Type != "supergroup"))) || m.From.IsBot ||
					(m.Text == "" && m.Location == nil && m.Voice == nil && m.Audio == nil && len(m.Photo) == 0 && m.Document == nil) {
					continue
				}
				date := time.Unix(m.Date, 0)
				if date.Before(since) {
					continue
				}
				msg := Message{
					ChatID: m.Chat.ID, MessageID: m.MessageID, UserID: m.From.ID, ChatType: m.Chat.Type, Username: m.From.Username,
					FirstName: m.From.FirstName, Text: m.Text, Date: date,
				}
				if m.ReplyToMessage != nil {
					msg.ReplyText = m.ReplyToMessage.Text
					msg.ReplyToID = m.ReplyToMessage.MessageID
					msg.ReplyToBot = m.ReplyToMessage.From.IsBot
				}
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
				if !yield(msg) {
					return
				}
			}
		}
	}
}

// Send delivers Markdown to a chat as Telegram HTML. A Bot API entity parse
// error is retried as safe plain text, so a surprising model response never
// makes Ziz silently lose an answer.
func (c *Client) Send(ctx context.Context, chatID int64, text string) error {
	return c.sendText(ctx, chatID, text, 0, nil)
}

func (c *Client) sendText(ctx context.Context, chatID int64, markdown string, replyTo int64, markup any) error {
	for i, part := range render.TelegramChunks(markdown) {
		params := map[string]any{"chat_id": chatID, "text": part, "parse_mode": "HTML"}
		if i == 0 && replyTo != 0 {
			params["reply_parameters"] = map[string]any{"message_id": replyTo}
		}
		if i == 0 && markup != nil {
			params["reply_markup"] = markup
		}
		err := c.callWithRetry(ctx, "sendMessage", params, nil)
		if isParseError(err) {
			return c.sendPlainText(ctx, chatID, render.Plain(markdown), replyTo, markup)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) sendPlainText(ctx context.Context, chatID int64, text string, replyTo int64, markup any) error {
	for i, part := range chunks(text, maxText) {
		params := map[string]any{"chat_id": chatID, "text": part}
		if i == 0 && replyTo != 0 {
			params["reply_parameters"] = map[string]any{"message_id": replyTo}
		}
		if i == 0 && markup != nil {
			params["reply_markup"] = markup
		}
		if err := c.callWithRetry(ctx, "sendMessage", params, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) callWithRetry(ctx context.Context, method string, params, out any) error {
	err := c.call(ctx, method, params, out)
	var ae *apiError
	if !errors.As(err, &ae) || ae.RetryAfter <= 0 {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(ae.RetryAfter) * time.Second):
	}
	return c.call(ctx, method, params, out)
}

func isParseError(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == http.StatusBadRequest &&
		(strings.Contains(strings.ToLower(ae.Desc), "parse entities") || strings.Contains(strings.ToLower(ae.Desc), "can't parse"))
}

// SendPhoto delivers a PNG screenshot with an optional caption.
func (c *Client) SendPhoto(ctx context.Context, chatID int64, png []byte, caption string) error {
	err := c.sendPhoto(ctx, chatID, png, render.Telegram(caption), true)
	if isParseError(err) {
		return c.sendPhoto(ctx, chatID, png, render.Plain(caption), false)
	}
	return err
}

func (c *Client) sendPhoto(ctx context.Context, chatID int64, png []byte, caption string, html bool) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	if html {
		_ = w.WriteField("parse_mode", "HTML")
	}
	f, err := w.CreateFormFile("photo", "browser.png")
	if err != nil {
		return err
	}
	if _, err = f.Write(png); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendPhoto", c.BaseURL, c.Token), &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var env struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err = json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("telegram: HTTP %d: decode: %w", resp.StatusCode, err)
	}
	if !env.OK {
		return &apiError{Code: env.ErrorCode, Desc: env.Description}
	}
	return nil
}

// AskLocation sends text with a one-tap "share location" button under the
// keyboard. The button disappears after it is used.
func (c *Client) AskLocation(ctx context.Context, chatID int64, text, button string) error {
	return c.call(ctx, "sendMessage", map[string]any{
		"chat_id":    chatID,
		"text":       render.Telegram(text),
		"parse_mode": "HTML",
		"reply_markup": map[string]any{
			"keyboard":          [][]map[string]any{{{"text": button, "request_location": true}}},
			"resize_keyboard":   true,
			"one_time_keyboard": true,
		},
	}, nil)
}

// Typing shows "Ziz печатает…" for ~5 seconds.
func (c *Client) Typing(ctx context.Context, chatID int64) {
	_ = c.call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
}

// DownloadFile fetches a voice note's or audio file's bytes via getFile. It
// never touches disk — the bytes live only in memory for the transcription call.
func (c *Client) DownloadFile(ctx context.Context, fileID string) ([]byte, error) {
	var out struct {
		FilePath string `json:"file_path"`
	}
	if err := c.call(ctx, "getFile", map[string]any{"file_id": fileID}, &out); err != nil {
		return nil, err
	}
	if out.FilePath == "" {
		return nil, errors.New("telegram: getFile returned no file_path")
	}
	url := fmt.Sprintf("%s/file/bot%s/%s", c.BaseURL, c.Token, out.FilePath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram: file download HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 25<<20)) // OpenAI's own transcription cap is 25MB
}

func chunks(s string, n int) []string {
	var out []string
	for len(s) > n {
		cut := n
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return append(out, s)
}
