package telegram

import "context"

// GroupAdministrators returns the non-bot administrators, not a complete roster.
func (c *Client) GroupAdministrators(ctx context.Context, chatID int64) ([]User, error) {
	var members []struct {
		User tgUser `json:"user"`
	}
	if err := c.call(ctx, "getChatAdministrators", map[string]any{"chat_id": chatID}, &members); err != nil {
		return nil, err
	}
	users := make([]User, 0, len(members))
	for _, member := range members {
		u := member.User
		if !u.IsBot && u.ID != 0 {
			users = append(users, User{ID: u.ID, FirstName: u.FirstName, Username: u.Username})
		}
	}
	return users, nil
}
