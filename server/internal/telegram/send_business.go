package telegram

import (
	"context"

	"github.com/rauan/ziz/internal/render"
)

// SendBusinessMessage sends through a Telegram Business connection. Callers
// must reach this only after the owner has explicitly confirmed the draft.
func (c *Client) SendBusinessMessage(ctx context.Context, chatID int64, connectionID, text string) error {
	params := map[string]any{
		"chat_id":                chatID,
		"business_connection_id": connectionID,
		"text":                   render.Telegram(text),
		"parse_mode":             "HTML",
	}
	err := c.callWithRetry(ctx, "sendMessage", params, nil)
	if isParseError(err) {
		params["text"] = render.Plain(text)
		delete(params, "parse_mode")
		err = c.callWithRetry(ctx, "sendMessage", params, nil)
	}
	return err
}

// SendBusinessCard sends a client-facing confirmation through its connection.
func (c *Client) SendBusinessCard(ctx context.Context, chatID int64, connectionID, text string, rows [][]InlineButton) error {
	params := map[string]any{"chat_id": chatID, "business_connection_id": connectionID, "text": render.Telegram(text), "parse_mode": "HTML", "reply_markup": inlineKeyboard(rows)}
	err := c.callWithRetry(ctx, "sendMessage", params, nil)
	if isParseError(err) {
		params["text"] = render.Plain(text)
		delete(params, "parse_mode")
		err = c.callWithRetry(ctx, "sendMessage", params, nil)
	}
	return err
}
