// Package photoaction classifies images for a single proposed action.
package photoaction

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
)

type Kind string

const (
	Other     Kind = "other"
	Event     Kind = "event"
	Schedule  Kind = "schedule"
	Bill      Kind = "bill"
	Fine      Kind = "fine"
	Invoice   Kind = "invoice"
	Foreign   Kind = "foreign"
	PriceList Kind = "price_list"
)

type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// PriceListItem keeps absent prices and durations distinct from zero.
type PriceListItem struct {
	Name            string   `json:"name"`
	Price           *float64 `json:"price,omitempty"`
	Currency        string   `json:"currency,omitempty"`
	DurationMinutes *int     `json:"duration_minutes,omitempty"`
}
type EventFields struct {
	Title    string `json:"title"`
	StartsAt string `json:"starts_at"`
	Address  string `json:"address"`
}
type Fields struct {
	Lang            string          `json:"lang,omitempty"`
	Description     string          `json:"description,omitempty"`
	Summary         string          `json:"summary"`
	Title           string          `json:"title"`
	StartsAt        string          `json:"starts_at"`
	Address         string          `json:"address"`
	DueAt           string          `json:"due_at"`
	Payee           string          `json:"payee"`
	Reference       string          `json:"reference"`
	Total           float64         `json:"total"`
	Currency        string          `json:"currency"`
	Items           []Item          `json:"items"`
	PriceList       []PriceListItem `json:"price_list,omitempty"`
	Events          []EventFields   `json:"events"`
	Translation     string          `json:"translation"`
	Recommendations []string        `json:"recommendations"`
}
type Classification struct {
	Kind       Kind    `json:"kind"`
	Confidence float64 `json:"confidence"`
	Fields     Fields  `json:"fields"`
}

// Parse rejects malformed, partial or non-schema JSON without retaining its contents.
func Parse(raw string) Classification {
	fallback := Classification{Kind: Other}
	if len(raw) > 65536 || !uniqueJSONKeys(raw) {
		return fallback
	}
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
	case Event, Schedule, Bill, Fine, Invoice, Foreign, PriceList, Other:
	default:
		return fallback
	}
	if math.IsNaN(c.Confidence) || c.Confidence < 0 || c.Confidence > 1 || len(c.Fields.Items) > 50 || len(c.Fields.PriceList) > 50 || len(c.Fields.Events) > 50 || len(c.Fields.Recommendations) > 3 || c.Fields.Total < 0 {
		return fallback
	}
	for _, item := range c.Fields.Items {
		if item.Price < 0 {
			return fallback
		}
	}
	for _, item := range c.Fields.PriceList {
		if strings.TrimSpace(item.Name) == "" || (item.Price != nil && (*item.Price < 0 || math.IsNaN(*item.Price) || math.IsInf(*item.Price, 0))) || (item.DurationMinutes != nil && (*item.DurationMinutes <= 0 || *item.DurationMinutes > 1440)) {
			return fallback
		}
	}
	// Require all top-level fields, including zero confidence and an object fields.
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &envelope) != nil || len(envelope) != 3 || len(bytes.TrimSpace(envelope["fields"])) == 0 || bytes.Equal(bytes.TrimSpace(envelope["fields"]), []byte("null")) || len(envelope["confidence"]) == 0 || bytes.Equal(bytes.TrimSpace(envelope["confidence"]), []byte("null")) {
		return fallback
	}
	if !safeFields(c.Fields) {
		return fallback
	}
	return c
}

var sensitiveNumber = regexp.MustCompile(`(?:\d[ -]?){11,18}\d`)

func safeFields(f Fields) bool {
	values := []string{f.Description, f.Summary, f.Title, f.StartsAt, f.Address, f.DueAt, f.Payee, f.Reference, f.Currency, f.Translation}
	for _, it := range f.Items {
		values = append(values, it.Name)
	}
	for _, it := range f.PriceList {
		values = append(values, it.Name, it.Currency)
	}
	for _, event := range f.Events {
		values = append(values, event.Title, event.StartsAt, event.Address)
	}
	values = append(values, f.Recommendations...)
	for _, value := range values {
		if len(value) > 4000 || sensitiveNumber.MatchString(value) {
			return false
		}
	}
	return true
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

// uniqueJSONKeys rejects ambiguous duplicate keys at every nesting level.
func uniqueJSONKeys(raw string) bool {
	d := json.NewDecoder(strings.NewReader(raw))
	var value func() bool
	value = func() bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return false
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	if !value() {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
