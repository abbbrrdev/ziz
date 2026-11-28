// Package photoaction classifies images for a single proposed action.
package photoaction

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
)

type Kind string

const (
	Other    Kind = "other"
	Event    Kind = "event"
	Schedule Kind = "schedule"
	Bill     Kind = "bill"
	Fine     Kind = "fine"
	Invoice  Kind = "invoice"
	Foreign  Kind = "foreign"
)

type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}
type EventFields struct {
	Title    string `json:"title"`
	StartsAt string `json:"starts_at"`
	Address  string `json:"address"`
}
type Fields struct {
	Summary         string        `json:"summary"`
	Title           string        `json:"title"`
	StartsAt        string        `json:"starts_at"`
	Address         string        `json:"address"`
	DueAt           string        `json:"due_at"`
	Payee           string        `json:"payee"`
	Reference       string        `json:"reference"`
	Total           float64       `json:"total"`
	Currency        string        `json:"currency"`
	Items           []Item        `json:"items"`
	Events          []EventFields `json:"events"`
	Translation     string        `json:"translation"`
	Recommendations []string      `json:"recommendations"`
}
type Classification struct {
	Kind       Kind    `json:"kind"`
	Confidence float64 `json:"confidence"`
	Fields     Fields  `json:"fields"`
}

// Parse rejects malformed, partial or non-schema JSON without retaining its contents.
func Parse(raw string) Classification {
	fallback := Classification{Kind: Other}
	var c Classification
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return fallback
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fallback
	}
	switch c.Kind {
	case Event, Schedule, Bill, Fine, Invoice, Foreign, Other:
	default:
		return fallback
	}
	if math.IsNaN(c.Confidence) || c.Confidence < 0 || c.Confidence > 1 || len(c.Fields.Items) > 50 || len(c.Fields.Events) > 50 || len(c.Fields.Recommendations) > 3 || c.Fields.Total < 0 {
		return fallback
	}
	for _, item := range c.Fields.Items {
		if item.Price < 0 {
			return fallback
		}
	}
	// Require all top-level fields, including zero confidence and an object fields.
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &envelope) != nil || len(envelope) != 3 || len(bytes.TrimSpace(envelope["fields"])) == 0 || bytes.Equal(bytes.TrimSpace(envelope["fields"]), []byte("null")) || len(envelope["confidence"]) == 0 {
		return fallback
	}
	return c
}

//go:embed prompts/photo_action.md
var prompt string

type Model interface {
	Create(context.Context, claude.Request) (*claude.Response, error)
}
type Classifier struct{ model Model }

func New(model Model) *Classifier { return &Classifier{model: model} }
func (c *Classifier) Classify(ctx context.Context, in photo.Input, lang string) (Classification, error) {
	resp, err := c.model.Create(ctx, claude.Request{MaxTokens: 1800, System: []claude.Block{{Type: "text", Text: prompt}}, Messages: []claude.Message{claude.UserImage("User language: "+lang+"\nCaption: "+in.Caption, in.MIME, in.Bytes)}})
	if err != nil {
		return Classification{}, err
	}
	return Parse(resp.Text()), nil
}
