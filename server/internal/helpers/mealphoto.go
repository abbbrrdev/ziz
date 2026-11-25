package helpers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/helpers/prompts"
	"github.com/rauan/ziz/internal/photo"
)

// mustLoadMealPrompt reads prompts/*.md at package init — a read error
// here means a broken build, not a runtime condition. Named distinctly
// from templates.go's own helpers to avoid any naming confusion between
// the two files' very different jobs (see templates.go's StarterTemplates,
// which are canned messages sent to the person, not model prompts).
func mustLoadMealPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("helpers/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
}

// MealEstimate is the one small, safe result a photo of a plate produces —
// deliberately not internal/photo.Classification: the meal tracker is not
// another photo "kind" in that closed vocabulary, it is its own one-shot,
// discard-after-use vision call, so it stays independent of that package's
// Kind enum and classification pipeline (see docs/architecture/helpers.md).
type MealEstimate struct {
	IsFood bool   `json:"is_food"` // true only when the model confidently sees food or drink
	Note   string `json:"note"`    // one short, friendly, judgment-free description — never a calorie number
}

// LLM is the minimal surface this package needs from a model client —
// matches internal/agent.LLM without importing internal/agent.
type LLM interface {
	Create(ctx context.Context, req claude.Request) (*claude.Response, error)
}

// MealClassifier makes exactly one cloud vision request for a normalized
// photo and discards the image bytes immediately afterwards — nothing is
// ever written to disk, same privacy posture as internal/photo.
type MealClassifier struct{ llm LLM }

func NewMealClassifier(llm LLM) *MealClassifier { return &MealClassifier{llm: llm} }

func (c *MealClassifier) Estimate(ctx context.Context, raw []byte, mime, caption string) (MealEstimate, error) {
	if c == nil || c.llm == nil {
		return MealEstimate{}, errors.New("распознавание фото не настроено")
	}
	in, err := photo.Normalize(photo.Input{Bytes: raw, MIME: mime, Caption: caption})
	if err != nil {
		return MealEstimate{}, err
	}
	caption = in.Caption
	if caption == "" {
		caption = "(подписи нет)"
	}
	resp, err := c.llm.Create(ctx, claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: mealPrompt}},
		Messages:  []claude.Message{claude.UserImage("Caption from the person: "+caption, in.MIME, in.Bytes)},
	})
	if err != nil {
		return MealEstimate{}, err
	}
	raw2 := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(resp.Text()), "```"), "```json"))
	var out MealEstimate
	if err := json.Unmarshal([]byte(raw2), &out); err != nil {
		return MealEstimate{}, errors.New("модель не вернула описание фото")
	}
	if !out.IsFood {
		return MealEstimate{IsFood: false}, nil
	}
	out.Note = compact(out.Note, 240)
	if out.Note == "" {
		return MealEstimate{}, errors.New("модель не описала фото")
	}
	return out, nil
}

var mealPrompt = mustLoadMealPrompt("mealphoto.md")
