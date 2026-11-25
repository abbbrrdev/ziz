package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/photo"
)

type searchToolCaller interface {
	CallTool(context.Context, string, json.RawMessage) (string, error)
}

type mcpPhotoShopper struct {
	client searchToolCaller
	tool   string
	input  webSearchInput
}

// webSearchInput is derived from the MCP tool schema at connection time. It
// keeps photo-shop compatible with search servers which require both the
// query and an explicit search objective, while failing clearly if a server
// later starts requiring an input photo-shop cannot safely invent.
type webSearchInput struct {
	required         map[string]bool
	properties       map[string]json.RawMessage
	allowsAdditional bool
	err              error
}

// newMCPPhotoShopper uses only the configured search server and its
// read-only web_search tool. An unavailable or differently named server does
// not affect the ordinary photo flow.
func newMCPPhotoShopper(servers []agent.MCPServer) photoShopper {
	for _, server := range servers {
		if !strings.EqualFold(strings.TrimSpace(server.Name), "search") || server.Client == nil {
			continue
		}
		for _, tool := range server.Tools {
			if tool.Name == "web_search" {
				return &mcpPhotoShopper{client: server.Client, tool: tool.Name, input: parseWebSearchInput(tool.InputSchema)}
			}
		}
	}
	return nil
}

func (s *mcpPhotoShopper) Search(ctx context.Context, product photo.ProductDescription) ([]shopResult, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] product search is not configured")
	}
	args, err := s.input.arguments(product)
	if err != nil {
		return nil, err
	}
	raw, err := s.client.CallTool(ctx, s.tool, args)
	if err != nil {
		return nil, err
	}
	return parseShopResults(raw), nil
}

func parseWebSearchInput(raw json.RawMessage) webSearchInput {
	input := webSearchInput{allowsAdditional: true}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		input.err = errors.New("web_search has no usable input schema")
		return input
	}
	var schema struct {
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties json.RawMessage            `json:"additionalProperties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		input.err = fmt.Errorf("decode web_search input schema: %w", err)
		return input
	}
	input.required = make(map[string]bool, len(schema.Required))
	for _, name := range schema.Required {
		input.required[name] = true
		if name != "objective" && name != "search_queries" {
			input.err = fmt.Errorf("web_search requires unsupported input %q", name)
			return input
		}
	}
	input.properties = schema.Properties
	if len(schema.AdditionalProperties) > 0 {
		var allowed bool
		if json.Unmarshal(schema.AdditionalProperties, &allowed) == nil {
			input.allowsAdditional = allowed
		}
	}
	for _, name := range []string{"objective", "search_queries"} {
		if !input.accepts(name) {
			input.err = fmt.Errorf("web_search input schema does not accept %q", name)
			return input
		}
	}
	return input
}

func (input webSearchInput) accepts(name string) bool {
	if input.required[name] {
		return true
	}
	if _, ok := input.properties[name]; ok {
		return true
	}
	return input.allowsAdditional
}

func (input webSearchInput) arguments(product photo.ProductDescription) (json.RawMessage, error) {
	if input.err != nil {
		return nil, input.err
	}
	values := map[string]any{
		"objective":      productSearchObjective(product),
		"search_queries": []string{productSearchQuery(product)},
	}
	args := make(map[string]any, len(values))
	for name := range input.required {
		value, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("web_search requires unsupported input %q", name)
		}
		args[name] = value
	}
	// Send both supported inputs even when the server marks either optional:
	// the objective narrows results to KZ retailers and price-bearing links.
	for name, value := range values {
		if !input.accepts(name) {
			return nil, fmt.Errorf("web_search input schema does not accept %q", name)
		}
		args[name] = value
	}
	return json.Marshal(args)
}
