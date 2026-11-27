package telegram

import "context"

// CreateChatInviteLink calls Bot API's createChatInviteLink (задача 53):
// it only ever succeeds if this bot is an administrator of chatID with the
// "invite users" right — there is no Bot API method to create a chat itself,
// a person always creates the group and adds the bot first. name is the
// link's own label inside Telegram (not shown to people who join through
// it), capped at 32 runes by the API.
func (c *Client) CreateChatInviteLink(ctx context.Context, chatID int64, name string) (string, error) {
	if len(name) > 32 {
		name = name[:32]
	}
	var out struct {
		InviteLink string `json:"invite_link"`
	}
	params := map[string]any{"chat_id": chatID}
	if name != "" {
		params["name"] = name
	}
	if err := c.call(ctx, "createChatInviteLink", params, &out); err != nil {
		return "", err
	}
	return out.InviteLink, nil
}
