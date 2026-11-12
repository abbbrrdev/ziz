package app

import (
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/rfq"
	"github.com/rauan/ziz/internal/rich"
)

// rfqComparison turns deterministic ranks into the shared rich card. This
// becomes a Telegram Widget/card or WhatsApp numbered list+poll automatically.
func rfqComparison(r rfq.RFQ) rich.Options {
	items := make([]rich.Option, 0, len(r.Venues))
	for _, x := range rfq.Rank(r) {
		title := x.Venue.Name
		var tags []string
		if x.BestPrice {
			tags = append(tags, "лучшее по цене")
		}
		if x.BestConditions {
			tags = append(tags, "лучшее по условиям")
		}
		if len(tags) > 0 {
			title += " — " + strings.Join(tags, ", ")
		}
		subtitle := quoteSubtitle(x)
		if x.Venue.Rating > 0 {
			if subtitle != "" {
				subtitle += " · "
			}
			subtitle += fmt.Sprintf("рейтинг %.1f", x.Venue.Rating)
		}
		items = append(items, rich.Option{Title: title, Subtitle: subtitle, Price: quotePrice(x), URL: x.Venue.URL, MapURL: x.Venue.MapURL,
			Choice: fmt.Sprintf("выбираю место «%s» из запроса %s", x.Venue.Name, r.ID)})
	}
	note := "Ответы собраны. Выбери место — я подтвержу бронь, остальным вежливо откажу."
	if !r.Deadline.IsZero() {
		note = "Сравнение по состоянию на сейчас. " + note
	}
	return rich.Options{Title: "Сравнил предложения", Items: items, Note: note}
}

func quoteSubtitle(x rfq.Ranked) string {
	var parts []string
	switch x.Quote.Available {
	case "yes":
		parts = append(parts, "✅ дата свободна")
	case "no":
		parts = append(parts, "⛔ нет мест")
	default:
		parts = append(parts, "⌛ нет точного ответа")
	}
	if x.Quote.Deposit > 0 {
		parts = append(parts, fmt.Sprintf("депозит %d ₸", x.Quote.Deposit))
	}
	if len(x.Quote.Conditions) > 0 {
		parts = append(parts, strings.Join(x.Quote.Conditions, ", "))
	}
	if x.Quote.Notes != "" {
		parts = append(parts, x.Quote.Notes)
	}
	return strings.Join(parts, " · ")
}

func quotePrice(x rfq.Ranked) string {
	var parts []string
	if x.Quote.PricePerPerson > 0 {
		parts = append(parts, fmt.Sprintf("%d ₸/чел", x.Quote.PricePerPerson))
	}
	if x.EffectiveTotal > 0 {
		parts = append(parts, fmt.Sprintf("итого %d ₸", x.EffectiveTotal))
	}
	return strings.Join(parts, " · ")
}
