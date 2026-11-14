package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/photo"
)

// photoShopper is deliberately small so the photo flow can be tested without
// a live MCP server. It receives only the visual description, never photo
// bytes or a person's handle.
type photoShopper interface {
	Search(context.Context, photo.ProductDescription) ([]shopResult, error)
}

type shopResult struct {
	Title string
	Price string
	URL   string
}

type searchToolCaller interface {
	CallTool(context.Context, string, json.RawMessage) (string, error)
}

type mcpPhotoShopper struct {
	client searchToolCaller
	tool   string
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
				return &mcpPhotoShopper{client: server.Client, tool: tool.Name}
			}
		}
	}
	return nil
}

func (s *mcpPhotoShopper) Search(ctx context.Context, product photo.ProductDescription) ([]shopResult, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("поиск вещей не настроен")
	}
	args, err := json.Marshal(struct {
		SearchQueries []string `json:"search_queries"`
	}{SearchQueries: []string{productSearchQuery(product)}})
	if err != nil {
		return nil, err
	}
	raw, err := s.client.CallTool(ctx, s.tool, args)
	if err != nil {
		return nil, err
	}
	return parseShopResults(raw), nil
}

func productSearchQuery(product photo.ProductDescription) string {
	parts := []string{product.Brand, product.Color, product.Material, product.Type}
	parts = append(parts, product.Features...)
	parts = append(parts, "купить Казахстан Kaspi Wildberries Ozon Lamoda")
	return strings.Join(nonEmpty(parts), " ")
}

func (m *photoManager) shop(ctx context.Context, owner string, product photo.ProductDescription) {
	if strings.TrimSpace(product.Type) == "" {
		_ = m.r.Send(ctx, owner, "Не смог уверенно выделить вещь на фото. Пришли её крупнее или с другой стороны.")
		return
	}
	if m.shopper == nil {
		_ = m.r.Send(ctx, owner, "Сейчас не могу поискать магазины. Попробуй чуть позже.")
		return
	}
	stop := showTyping(ctx, m.r, owner)
	results, err := m.shopper.Search(ctx, product)
	stop()
	if err != nil {
		m.a.log.Warn("photo shop: search", "owner", owner, "err", err)
		_ = m.r.Send(ctx, owner, "Сейчас не смог поискать магазины. Попробуй чуть позже.")
		return
	}

	description := productDescription(product)
	if len(results) == 0 {
		_ = m.r.Send(ctx, owner, description+"\nТочного совпадения в выдаче не нашёл. Попробуй прислать фото без бликов или крупный план вещи.")
		return
	}
	_ = m.r.Send(ctx, owner, description+"\nТочное совпадение по фото не гарантирую — вот похожие варианты:")
	for i, result := range results {
		line := fmt.Sprintf("%d. %s", i+1, result.Title)
		if result.Price != "" {
			line += " — " + result.Price
		}
		_ = m.r.Send(ctx, owner, line)
		// A bare URL must be its own outgoing message so messengers can make a
		// preview and never hide it behind surrounding text.
		_ = m.r.Send(ctx, owner, result.URL)
	}
}

func productDescription(product photo.ProductDescription) string {
	words := nonEmpty([]string{product.Color, product.Type})
	description := "Похоже, это " + strings.Join(words, " ") + "."
	if product.Material != "" {
		description += " Материал: " + product.Material + "."
	}
	if product.Brand != "" {
		description += " Видимый бренд: " + product.Brand + "."
	}
	if len(product.Features) > 0 {
		description += " Признаки: " + strings.Join(product.Features, ", ") + "."
	}
	return description
}

func nonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func photoShopRequest(caption string) bool {
	caption = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(caption), "ё", "е"))
	for _, phrase := range []string{"что это", "что за", "где купить", "где найти", "купить", "найди", "найти", "какая модель", "что на фото"} {
		if strings.Contains(caption, phrase) {
			return true
		}
	}
	return false
}

func photoIdentityRequest(caption string) bool {
	caption = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(caption), "ё", "е"))
	for _, phrase := range []string{"кто это", "кто на фото", "опознай", "узнай человека", "идентифицир"} {
		if strings.Contains(caption, phrase) {
			return true
		}
	}
	return false
}

var (
	shopURLPattern = regexp.MustCompile(`https?://[^\s<>"']+`)
	shopPrice      = regexp.MustCompile(`(?i)(?:₸\s*[0-9][0-9\s,.]*|[0-9][0-9\s,.]*(?:₸|тенге|kzt))`)
)

// parseShopResults accepts the usual JSON-shaped MCP search result while
// keeping a text-only fallback for servers that return formatted snippets.
func parseShopResults(raw string) []shopResult {
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err == nil {
		var out []shopResult
		collectShopResults(value, map[string]bool{}, &out)
		if len(out) > 0 {
			return out
		}
	}
	var out []shopResult
	for _, rawURL := range shopURLPattern.FindAllString(raw, 5) {
		if result, ok := cleanShopResult(shopResult{Title: "Вариант", URL: strings.TrimRight(rawURL, ".,;:)")}); ok {
			result.Title = fmt.Sprintf("Вариант %d", len(out)+1)
			out = append(out, result)
		}
	}
	return out
}

func collectShopResults(value any, seen map[string]bool, out *[]shopResult) {
	if len(*out) >= 5 {
		return
	}
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			collectShopResults(item, seen, out)
			if len(*out) >= 5 {
				return
			}
		}
	case map[string]any:
		if result, ok := shopResultFromMap(value); ok && !seen[result.URL] {
			seen[result.URL] = true
			*out = append(*out, result)
		}
		for _, key := range []string{"results", "data", "items", "organic_results", "web_results"} {
			if child, ok := value[key]; ok {
				collectShopResults(child, seen, out)
			}
		}
	}
}

func shopResultFromMap(values map[string]any) (shopResult, bool) {
	result := shopResult{
		Title: firstSearchString(values, "title", "name"),
		Price: firstSearchString(values, "price", "formatted_price"),
		URL:   firstSearchString(values, "url", "link", "href", "source_url"),
	}
	if result.Price == "" {
		result.Price = shopPrice.FindString(firstSearchString(values, "description", "snippet", "content"))
	}
	return cleanShopResult(result)
}

func firstSearchString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := values[key]; ok {
			switch value := value.(type) {
			case string:
				if value = strings.TrimSpace(value); value != "" {
					return value
				}
			case json.Number:
				return value.String()
			}
		}
	}
	return ""
}

func cleanShopResult(result shopResult) (shopResult, bool) {
	result.Title = shopText(result.Title, 180)
	result.Price = shopText(result.Price, 80)
	if result.Title == "" {
		return shopResult{}, false
	}
	u, err := url.Parse(strings.TrimSpace(result.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(result.URL) > 1800 || strings.ContainsAny(result.URL, "\r\n") {
		return shopResult{}, false
	}
	result.URL = u.String()
	return result, true
}

func shopText(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}
