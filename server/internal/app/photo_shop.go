package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/usage"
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

func productSearchQuery(product photo.ProductDescription) string {
	parts := []string{product.Brand, product.Color, product.Material, product.Type}
	parts = append(parts, product.Features...)
	parts = append(parts, "купить Казахстан Kaspi Wildberries Ozon Lamoda")
	return strings.Join(nonEmpty(parts), " ")
}

func productSearchObjective(product photo.ProductDescription) string {
	parts := []string{product.Brand, product.Color, product.Material, product.Type}
	parts = append(parts, product.Features...)
	return "Найти, где купить в Казахстане: " + strings.Join(nonEmpty(parts), ", ") +
		"; нужны магазины, цены в тенге и ссылки на товар"
}

func (m *photoManager) shop(ctx context.Context, owner string, product photo.ProductDescription) {
	lang := m.a.userLang(owner)
	if strings.TrimSpace(product.Type) == "" {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.shop_cant_identify"))
		return
	}
	if m.shopper == nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.shop_unavailable"))
		return
	}
	stop := showTyping(ctx, m.r, owner)
	results, err := m.shopper.Search(usage.With(ctx, owner, usage.FeaturePhoto), product)
	stop()
	if err != nil {
		m.a.log.Warn("photo shop: search", "owner", owner, "err", err)
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.shop_search_failed"))
		return
	}

	description := productDescription(product, lang)
	if len(results) == 0 {
		_ = m.r.Send(ctx, owner, description+"\n"+i18n.T(lang, "photo.shop_no_exact_match"))
		return
	}
	_ = m.r.Send(ctx, owner, description+"\n"+i18n.T(lang, "photo.shop_similar_results"))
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

func productDescription(product photo.ProductDescription, lang string) string {
	words := nonEmpty([]string{product.Color, product.Type})
	description := i18n.T(lang, "photo.shop_looks_like", strings.Join(words, " "))
	if product.Material != "" {
		description += " " + i18n.T(lang, "photo.shop_material", product.Material)
	}
	if product.Brand != "" {
		description += " " + i18n.T(lang, "photo.shop_brand", product.Brand)
	}
	if len(product.Features) > 0 {
		description += " " + i18n.T(lang, "photo.shop_features", strings.Join(product.Features, ", "))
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
