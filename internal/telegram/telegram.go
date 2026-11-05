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
	"net/http"
	"time"
	"unicode/utf8"
)

const maxText = 4096 // Telegram limit per message

type Client struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
	Log     *slog.Logger
}

func New(token string, log *slog.Logger) *Client {
	return &Client{
		Token: token, BaseURL: "https://api.telegram.org", Log: log,
		HTTP: &http.Client{Timeout: 60 * time.Second}, // > long-poll timeout
	}
}

// Message is one incoming text message from a private chat.
type Message struct {
	ChatID    int64
	UserID    int64
	Username  string // without "@", may be empty
	FirstName string
	Text      string
	Date      time.Time
}

type apiError struct {
	Code       int
	Desc       string
	RetryAfter int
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
					Date int64  `json:"date"`
					Text string `json:"text"`
					Chat struct {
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
			}
			err := c.call(ctx, "getUpdates", map[string]any{
				"offset": offset, "timeout": 30, "allowed_updates": []string{"message"},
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
				m := u.Message
				if m == nil || m.Chat.Type != "private" || m.From.IsBot || m.Text == "" {
					continue
				}
				date := time.Unix(m.Date, 0)
				if date.Before(since) {
					continue
				}
				msg := Message{
					ChatID: m.Chat.ID, UserID: m.From.ID, Username: m.From.Username,
					FirstName: m.From.FirstName, Text: m.Text, Date: date,
				}
				if !yield(msg) {
					return
				}
			}
		}
	}
}

// Send delivers text to a chat, splitting messages longer than Telegram's limit.
func (c *Client) Send(ctx context.Context, chatID int64, text string) error {
	for _, part := range chunks(text, maxText) {
		err := c.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": part}, nil)
		var ae *apiError
		if errors.As(err, &ae) && ae.RetryAfter > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(ae.RetryAfter) * time.Second):
			}
			err = c.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": part}, nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Typing shows "Ziz печатает…" for ~5 seconds.
func (c *Client) Typing(ctx context.Context, chatID int64) {
	_ = c.call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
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
