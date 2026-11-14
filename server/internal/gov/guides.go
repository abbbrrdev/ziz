package gov

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Guide is user-facing data loaded from guides/ru.json or guides/kk.json.
// Keeping copy out of Go makes facts and translations reviewable separately.
type Guide struct {
	Title string   `json:"title"`
	Steps []string `json:"steps"`
	Bring []string `json:"bring"`
	URL   string   `json:"url"`
	Note  string   `json:"note"`
}

//go:embed guides/ru.json
var guidesRU []byte

//go:embed guides/kk.json
var guidesKK []byte

func GuideFor(language, topic string) (Guide, error) {
	data := guidesRU
	if strings.EqualFold(strings.TrimSpace(language), "kk") {
		data = guidesKK
	}
	var guides map[string]Guide
	if err := json.Unmarshal(data, &guides); err != nil {
		return Guide{}, fmt.Errorf("load guides: %w", err)
	}
	guide, ok := guides[strings.TrimSpace(topic)]
	if !ok {
		return Guide{}, fmt.Errorf("unknown guide %q", topic)
	}
	return guide, nil
}

func GuideTopics(language string) ([]string, error) {
	data := guidesRU
	if strings.EqualFold(strings.TrimSpace(language), "kk") {
		data = guidesKK
	}
	var guides map[string]Guide
	if err := json.Unmarshal(data, &guides); err != nil {
		return nil, fmt.Errorf("load guides: %w", err)
	}
	out := make([]string, 0, len(guides))
	for topic := range guides {
		out = append(out, topic)
	}
	return out, nil
}
