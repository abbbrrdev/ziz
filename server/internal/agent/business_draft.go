package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/claude"
)

var (
	businessDraftPrompt       = mustLoadPrompt("business_draft.md")
	businessDraftSystemPrompt = mustLoadPrompt("business_draft_system.md")
)

// DraftBusinessReply makes a reply suggestion for a Telegram Business chat.
// It intentionally bypasses Handle: the other person's messages must not be
// written to the owner's usual history, memory or tool context.
func (a *Agent) DraftBusinessReply(ctx context.Context, owner string, history []business.Message) (string, error) {
	if len(history) == 0 {
		return "", errors.New("business: no message history")
	}
	u := a.store.User(owner, 0)
	var style strings.Builder
	for _, fact := range u.Facts {
		lower := strings.ToLower(fact)
		if strings.TrimSpace(fact) != "" && (strings.Contains(lower, "стил") || strings.Contains(lower, "пиш") || strings.Contains(lower, "тон") || strings.Contains(lower, "обращ") || strings.Contains(lower, "на ты") || strings.Contains(lower, "на вы")) {
			fmt.Fprintf(&style, "- %s\n", fact)
		}
	}
	if style.Len() == 0 {
		style.WriteString("- The owner's style isn't known yet: pick a natural, polite, short tone.\n")
	}

	var transcript strings.Builder
	for _, m := range history {
		role := "Other person"
		if m.Outgoing {
			role = "Owner"
		}
		fmt.Fprintf(&transcript, "%s: %s\n", role, m.Text)
	}
	prompt := fmt.Sprintf(businessDraftPrompt, style.String(), transcript.String())
	resp, err := a.llm.Create(ctx, claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: businessDraftSystemPrompt}},
		Messages:  []claude.Message{claude.UserText(prompt)},
	})
	if err != nil {
		return "", err
	}
	draft := strings.TrimSpace(resp.Text())
	if draft == "" {
		return "", errors.New("business: model returned an empty draft")
	}
	return draft, nil
}
