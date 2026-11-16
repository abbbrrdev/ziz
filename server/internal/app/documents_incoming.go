package app

import (
	"strings"

	"github.com/rauan/ziz/internal/agent"
)

// withDocumentReplyContext marks a terse reply to a Ziz document link for
// the agent. Telegram supplies the quoted text; iMessage does too through
// the relay. The marker is internal context, not a user-visible message.
func (a *app) withDocumentReplyContext(text, quoted string) string {
	if a.cfg == nil {
		return text
	}
	publicURL := strings.TrimRight(a.cfg.PublicURL, "/")
	if publicURL == "" || !strings.Contains(quoted, publicURL+"/d/") {
		return text
	}
	return strings.TrimSpace(text) + "\n" + agent.DocumentReplyContext
}
