package telegram

import "time"

// LastSuccessfulPoll returns the last successful getUpdates response, including empty responses.
// A zero time means no successful response has been received.
func (c *Client) LastSuccessfulPoll() time.Time {
	n := c.lastSuccessfulPoll.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}
