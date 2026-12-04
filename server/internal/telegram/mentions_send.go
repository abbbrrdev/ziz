package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
)

type Mention struct {
	ID   int64
	Name string
}

// SendMentions uses Telegram's text links to mention specific user IDs.
func (c *Client) SendMentions(ctx context.Context, chatID int64, text string, users []Mention) error {
	var b strings.Builder
	b.WriteString(html.EscapeString(text))
	for _, u := range users {
		if u.ID <= 0 {
			continue
		}
		name := strings.TrimSpace(u.Name)
		if name == "" {
			name = "участник"
		}
		fmt.Fprintf(&b, " <a href=\"tg://user?id=%d\">%s</a>", u.ID, html.EscapeString(name))
	}
	return c.callWithRetry(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": b.String(), "parse_mode": "HTML"}, nil)
}
