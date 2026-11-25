package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/research"
)

// researchSearcher is задача 34's web_search caller — the same pattern as
// photo_shop_mcp.go's newMCPPhotoShopper and docs_generate.go's
// newDocFactSearcher: find the configured "search" MCP server and call its
// web_search tool directly, no main model involved. A separate type (not a
// shared helper) because its objective/search_queries values differ from
// both of those — duplicating ~10 lines here is cheaper than coupling three
// unrelated features to one shared constructor.
type researchSearcher struct {
	client searchToolCaller
	input  webSearchInput
}

func newResearchSearcher(servers []agent.MCPServer) *researchSearcher {
	for _, server := range servers {
		if !strings.EqualFold(strings.TrimSpace(server.Name), "search") || server.Client == nil {
			continue
		}
		for _, tool := range server.Tools {
			if tool.Name == "web_search" {
				return &researchSearcher{client: server.Client, input: parseWebSearchInput(tool.InputSchema)}
			}
		}
	}
	return nil
}

// Search implements research.SearchFunc's shape as a method value.
func (s *researchSearcher) Search(ctx context.Context, query string) ([]research.SearchResult, error) {
	if s == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] search not configured (need search MCP server with web_search)")
	}
	args, err := researchSearchArguments(s.input, query)
	if err != nil {
		return nil, err
	}
	raw, err := s.client.CallTool(ctx, "web_search", args)
	if err != nil {
		return nil, err
	}
	return parseSearchResults(raw), nil
}

func researchSearchArguments(input webSearchInput, query string) (json.RawMessage, error) {
	if input.err != nil {
		return nil, input.err
	}
	values := map[string]any{
		"objective":      "найти источники и факты для исследования по запросу",
		"search_queries": []string{query},
	}
	args := make(map[string]any, len(values))
	for name := range input.required {
		v, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("web_search requires unsupported input %q", name)
		}
		args[name] = v
	}
	for name, v := range values {
		if !input.accepts(name) {
			return nil, fmt.Errorf("web_search input schema does not accept %q", name)
		}
		args[name] = v
	}
	return json.Marshal(args)
}

const maxSearchResults = 10

var searchURLPattern = regexp.MustCompile(`https?://[^\s<>"']+`)

// parseSearchResults accepts the usual JSON-shaped MCP search result
// (results/data/items/organic_results/web_results, same container keys
// photo_shop_mcp.go's parseShopResults already looks for) while keeping a
// text-only fallback for servers that return formatted snippets.
func parseSearchResults(raw string) []research.SearchResult {
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err == nil {
		var out []research.SearchResult
		collectSearchResults(value, map[string]bool{}, &out)
		if len(out) > 0 {
			return out
		}
	}
	var out []research.SearchResult
	for _, rawURL := range searchURLPattern.FindAllString(raw, maxSearchResults) {
		out = append(out, research.SearchResult{Title: "Источник", URL: strings.TrimRight(rawURL, ".,;:)")})
	}
	return out
}

func collectSearchResults(value any, seen map[string]bool, out *[]research.SearchResult) {
	if len(*out) >= maxSearchResults {
		return
	}
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			collectSearchResults(item, seen, out)
			if len(*out) >= maxSearchResults {
				return
			}
		}
	case map[string]any:
		if result, ok := searchResultFromMap(value); ok && !seen[result.URL] {
			seen[result.URL] = true
			*out = append(*out, result)
		}
		for _, key := range []string{"results", "data", "items", "organic_results", "web_results"} {
			if child, ok := value[key]; ok {
				collectSearchResults(child, seen, out)
			}
		}
	}
}

func searchResultFromMap(values map[string]any) (research.SearchResult, bool) {
	url := firstSearchString(values, "url", "link", "href", "source_url")
	if url == "" {
		return research.SearchResult{}, false
	}
	return research.SearchResult{
		Title:   firstSearchString(values, "title", "name"),
		URL:     url,
		Snippet: firstSearchString(values, "snippet", "description", "content", "excerpt"),
	}, true
}
