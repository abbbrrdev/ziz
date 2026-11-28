package telegram

import (
	"context"
	"errors"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/redact"
)

// SendStatus sends one plain-text message and returns its Telegram message ID.
// It does not split or automatically retry the send, avoiding duplicate statuses.
func (c *Client) SendStatus(ctx context.Context, chatID int64, text string) (int64, error) {
	if err := validateStatusText(text); err != nil {
		return 0, err
	}
	var result struct {
		MessageID int64 `json:"message_id"`
	}
	if err := c.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, &result); err != nil {
		return 0, redact.Secret(err, c.Token)
	}
	if result.MessageID <= 0 {
		return 0, errors.New("telegram: status response missing message ID")
	}
	return result.MessageID, nil
}

// EditStatus replaces the plain text of a previously sent status message.
func (c *Client) EditStatus(ctx context.Context, chatID, messageID int64, text string) error {
	if messageID <= 0 {
		return errors.New("telegram: invalid status message ID")
	}
	if err := validateStatusText(text); err != nil {
		return err
	}
	return redact.Secret(c.call(ctx, "editMessageText", map[string]any{"chat_id": chatID, "message_id": messageID, "text": text}, nil), c.Token)
}

func validateStatusText(text string) error {
	if text == "" || !utf8.ValidString(text) || len(utf16.Encode([]rune(text))) > maxText {
		return errors.New("telegram: invalid status text")
	}
	return nil
}
