package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
)

// PhotoClassifier makes exactly one cloud vision request for a normalized
// image. It has no tools and no conversation history, so an image cannot
// cause actions by itself or leak into the person's regular chat history.
type PhotoClassifier struct{ llm LLM }

func NewPhotoClassifier(llm LLM) *PhotoClassifier { return &PhotoClassifier{llm: llm} }

func (c *PhotoClassifier) Classify(ctx context.Context, in photo.Input) (photo.Classification, error) {
	if c == nil || c.llm == nil {
		return photo.Classification{}, errors.New("[internal note — do not quote, reply in the user's language] photo recognition isn't set up")
	}
	caption := strings.TrimSpace(in.Caption)
	if caption == "" {
		caption = "[internal note — do not quote, reply in the user's language] (no caption)"
	}
	resp, err := c.llm.Create(ctx, claude.Request{
		MaxTokens: 800,
		System:    []claude.Block{{Type: "text", Text: photoClassifierPrompt}},
		Messages:  []claude.Message{claude.UserImage("Caption from the person: "+caption, in.MIME, in.Bytes)},
	})
	if err != nil {
		return photo.Classification{}, err
	}
	raw := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(resp.Text()), "```"), "```json"))
	var out photo.Classification
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return photo.Classification{}, errors.New("[internal note — do not quote, reply in the user's language] model didn't return structured photo description")
	}
	if err := out.Validate(); err != nil {
		return photo.Classification{}, err
	}
	return out, nil
}

var photoClassifierPrompt = mustLoadPrompt("photo_classifier.md")
