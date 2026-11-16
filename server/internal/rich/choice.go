package rich

import (
	"errors"
	"strings"
)

// Choice is a compact answer button. Label is what a person sees; Value is
// the short, server-stored message which later returns to the agent.
type Choice struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Choices is the model-facing shape for a quick question or confirmation.
// It deliberately has no callback field: action ids are generated only by
// the server after validation.
type Choices struct {
	Title        string   `json:"title"`
	Buttons      []Choice `json:"buttons"`
	Confirmation bool     `json:"confirmation,omitempty"`
}

func (c Choices) Validate() error {
	if title := strings.TrimSpace(c.Title); title == "" || len([]rune(title)) > 160 {
		return errors.New("choice title must be 1–160 characters")
	}
	if len(c.Buttons) < 1 || len(c.Buttons) > 6 {
		return errors.New("choices need from 1 to 6 buttons")
	}
	seen := map[string]bool{}
	for _, button := range c.Buttons {
		label := strings.TrimSpace(button.Label)
		if label == "" || len([]rune(label)) > 24 {
			return errors.New("button label must be 1–24 characters")
		}
		if seen[label] {
			return errors.New("button labels must be different")
		}
		seen[label] = true
		if value := strings.TrimSpace(button.Value); value == "" || len([]rune(value)) > 160 {
			return errors.New("button value must be 1–160 characters")
		}
	}
	return nil
}
