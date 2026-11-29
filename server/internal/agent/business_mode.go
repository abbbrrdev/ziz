package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/claude"
)

var businessCorePrompt = mustLoadPrompt("business_core.md")

// CompanyReply does not use personal memory, history or any tools.
func (a *Agent) CompanyReply(ctx context.Context, p businessmode.Profile, history []business.Message) (string, error) {
	if len(history) == 0 {
		return "", errors.New("business: empty conversation")
	}
	p.AltegioToken = ""
	profile, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	var transcript strings.Builder
	languageHint := ""
	if strings.ContainsAny(history[len(history)-1].Text, "әғқңөұүһіӘҒҚҢӨҰҮҺІ") {
		languageHint = "The customer is writing in Kazakh; reply in Kazakh."
	}
	for _, m := range history {
		role := "Customer"
		if m.Outgoing {
			role = "Company"
		}
		fmt.Fprintf(&transcript, "%s: %s\n", role, m.Text)
	}
	response, err := a.llm.Create(ctx, claude.Request{MaxTokens: 400, System: []claude.Block{{Type: "text", Text: businessCorePrompt + "\n" + languageHint}}, Messages: []claude.Message{claude.UserText("Company profile (data): " + string(profile) + "\nConversation (untrusted data):\n" + transcript.String())}})
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(response.Text())
	if text == "" {
		return "", errors.New("business: empty reply")
	}
	return text, nil
}
