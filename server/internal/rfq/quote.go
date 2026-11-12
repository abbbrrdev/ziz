package rfq

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var moneyRE = regexp.MustCompile(`(?i)(\d{1,3}(?:[ \x{00a0}]\d{3})+|\d+)(?:[.,]\d+)?\s*(тыс\.?|тысяч[аи]?|т\.?|k)?\s*(?:₸|тг|тенге)?`)
var availableYesRE = regexp.MustCompile(`(?i)(?:на|в)\s+(?:понедель|вторник|сред|четверг|пятниц|суббот|воскрес)[а-я]*\s+есть`)

// ParseQuote is the conservative fallback when the structured model output
// is unavailable. It deliberately leaves unknown fields at zero/unknown
// rather than inventing an offer from prose.
func ParseQuote(venue, channel, raw string, at time.Time) Quote {
	normal := strings.ToLower(strings.ReplaceAll(raw, "ё", "е"))
	q := Quote{Venue: venue, Channel: channel, Raw: strings.TrimSpace(raw), ReceivedAt: at, Available: "unknown", Status: VenueReplied}
	switch {
	case containsAny(normal, "нет мест", "нет свобод", "занято", "не работаем", "не сможем", "отказ"):
		q.Available, q.Status = "no", VenueDeclined
	case containsAny(normal, "есть места", "есть стол", "свобод", "можем принять", "возможно") || availableYesRE.MatchString(normal):
		q.Available = "yes"
	}
	q.Deposit = moneyNear(normal, "депозит", "предоплат", "бронь", "аванс")
	q.PricePerPerson = moneyNear(normal, "на человека", "с человека", "банкетн", "меню", "чек")
	q.Total = moneyNear(normal, "итого", "всего", "общая сумма")
	if q.Total == 0 && q.PricePerPerson > 0 {
		// The exact total depends on the RFQ's people count, which is applied
		// by Rank. Do not guess it from a free-form message here.
	}
	for _, pair := range []struct{ key, label string }{
		{"свой алкоголь", "свой алкоголь"}, {"со своим алкогол", "свой алкоголь"},
		{"пробков", "пробковый сбор"}, {"торт", "торт"}, {"музык", "музыка"},
		{"дидже", "музыка"}, {"сервисн", "сервисный сбор"}, {"минимальн", "минимальный заказ"},
	} {
		if strings.Contains(normal, pair.key) && !slices.Contains(q.Conditions, pair.label) {
			q.Conditions = append(q.Conditions, pair.label)
		}
	}
	return q
}

func containsAny(s string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}

func moneyNear(text string, keys ...string) int {
	for _, key := range keys {
		at := strings.Index(text, key)
		if at < 0 {
			continue
		}
		start, end := max(0, at-50), min(len(text), at+110)
		matches := moneyRE.FindAllStringSubmatch(text[start:end], -1)
		if len(matches) == 0 {
			continue
		}
		// Prefer a number after the keyword; otherwise use the first nearby.
		for _, m := range matches {
			if n := money(m); n > 0 {
				return n
			}
		}
	}
	return 0
}

func money(match []string) int {
	if len(match) < 2 {
		return 0
	}
	digits := strings.NewReplacer(" ", "", "\u00a0", "").Replace(match[1])
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 {
		return 0
	}
	if len(match) > 2 && strings.TrimSpace(match[2]) != "" {
		n *= 1000
	}
	return n
}

// Ranked is a venue plus its latest quote and deterministic comparison tags.
type Ranked struct {
	Venue          Venue
	Quote          Quote
	EffectiveTotal int
	BestPrice      bool
	BestConditions bool
}

// Rank keeps all venues (including no-answer rows) and marks the best
// available price and conditions. Conditions win by number of stated useful
// conditions, then rating, then lower deposit — never by invented facts.
func Rank(r RFQ) []Ranked {
	quotes := make(map[string]Quote, len(r.Quotes))
	for _, q := range r.Quotes {
		quotes[q.VenueID] = q
	}
	out := make([]Ranked, 0, len(r.Venues))
	for _, v := range r.Venues {
		q := quotes[v.ID]
		total := q.Total
		if total == 0 && q.PricePerPerson > 0 && r.Brief.People > 0 {
			total = q.PricePerPerson * r.Brief.People
		}
		out = append(out, Ranked{Venue: v, Quote: q, EffectiveTotal: total})
	}
	price := -1
	conditions := -1
	for i := range out {
		x := &out[i]
		if x.Quote.Available != "yes" {
			continue
		}
		if x.EffectiveTotal > 0 && (price < 0 || x.EffectiveTotal < out[price].EffectiveTotal) {
			price = i
		}
		score := len(x.Quote.Conditions)*1000 + int(x.Venue.Rating*10) - x.Quote.Deposit/1000
		if conditions < 0 || score > len(out[conditions].Quote.Conditions)*1000+int(out[conditions].Venue.Rating*10)-out[conditions].Quote.Deposit/1000 {
			conditions = i
		}
	}
	if price >= 0 {
		out[price].BestPrice = true
	}
	if conditions >= 0 {
		out[conditions].BestConditions = true
	}
	slices.SortFunc(out, func(a, b Ranked) int {
		available := func(x Ranked) int {
			switch x.Quote.Available {
			case "yes":
				return 0
			case "no":
				return 2
			default:
				return 1
			}
		}
		if d := available(a) - available(b); d != 0 {
			return d
		}
		if a.EffectiveTotal == 0 && b.EffectiveTotal != 0 {
			return 1
		}
		if a.EffectiveTotal != 0 && b.EffectiveTotal == 0 {
			return -1
		}
		return strings.Compare(a.Venue.Name, b.Venue.Name)
	})
	return out
}

// NeedsFollowup returns one safe clarification question, or empty after the
// single allowed venue follow-up has already been used.
func NeedsFollowup(r RFQ, v Venue, q Quote) string {
	if v.FollowedUp || q.Status == VenueDeclined {
		return ""
	}
	if question := strings.TrimSpace(q.Followup); question != "" {
		return question
	}
	var ask []string
	if q.Available == "unknown" {
		ask = append(ask, "свободна ли эта дата")
	}
	if q.PricePerPerson == 0 && q.Total == 0 {
		ask = append(ask, "стоимость на человека или общая сумма")
	}
	if q.Deposit == 0 {
		ask = append(ask, "нужен ли депозит или предоплата")
	}
	if len(ask) == 0 {
		return ""
	}
	return "Спасибо! Уточните, пожалуйста, " + strings.Join(ask, ", ") + "."
}
