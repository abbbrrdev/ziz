package rich

import (
	"net/url"
	"strings"
)

// Link kinds for Options.Kind: they decide the label and emoji next to an
// item's URL. A cake list must never read "🎟 Билеты".
const (
	KindTickets = "tickets" // cinema/concert sessions — "🎟 Билеты"
	KindProduct = "product" // goods, menu items, cakes — "🛍 Подробнее" / "📋 Меню"
	KindPlace   = "place"   // venues, restaurants, barbers — "🌐 Сайт"
	KindLink    = "link"    // anything else — "🔗 Ссылка"
)

// ticketHosts are sites whose links are always ticket purchases.
var ticketHosts = []string{"kino.kz", "ticketon.kz", "kassir.kz", "sxodim.com", "afisha.", "tickets."}

// LinkKind is Kind when the model set a known one, otherwise a guess from
// the items: a ticket site → tickets, a map link → place, prices → product.
func (o Options) LinkKind() string {
	switch k := strings.ToLower(strings.TrimSpace(o.Kind)); k {
	case KindTickets, KindProduct, KindPlace, KindLink:
		return k
	}
	priced := false
	for _, it := range o.Items {
		if isTicketURL(it.URL) {
			return KindTickets
		}
		if it.MapURL != "" {
			return KindPlace
		}
		if strings.TrimSpace(it.Price) != "" {
			priced = true
		}
	}
	if priced {
		return KindProduct
	}
	return KindLink
}

func isTicketURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	for _, h := range ticketHosts {
		if strings.HasSuffix(host, h) || strings.HasPrefix(host, h) {
			return true
		}
	}
	return false
}

// SharedURL returns the one URL every linked item points to when there are
// at least two such items and they're all the same (e.g. a shop's home
// page). Callers then print it once instead of under every item.
func (o Options) SharedURL() string {
	shared, n := "", 0
	for _, it := range o.Items {
		if it.URL == "" {
			continue
		}
		if n > 0 && it.URL != shared {
			return ""
		}
		shared, n = it.URL, n+1
	}
	if n < 2 {
		return ""
	}
	return shared
}

// LinkEmoji is the emoji shown before an item's URL in a plain-text list.
func LinkEmoji(kind string) string {
	switch kind {
	case KindTickets:
		return "🎟"
	case KindProduct:
		return "🛍"
	case KindPlace:
		return "🌐"
	default:
		return "🔗"
	}
}

// SharedLinkEmoji is the emoji for the single line printed for SharedURL.
func SharedLinkEmoji(kind string) string {
	if kind == KindProduct {
		return "📋"
	}
	return LinkEmoji(kind)
}
