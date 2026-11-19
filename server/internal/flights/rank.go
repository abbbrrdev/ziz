package flights

import "sort"

// MaxResults is задача 47's "3-5 лучших вариантов" — Rank never returns
// more than this many offers.
const MaxResults = 5

// directPromotionMargin is "если прямой дороже ≤15% — показать его вторым".
const directPromotionMargin = 0.15

// Rank filters offers against maxPrice/directOnly (0/false = no filter),
// sorts by price, and — unless the cheapest offer is already direct —
// promotes the cheapest *direct* offer into position 2 when it costs no
// more than 15% over the overall cheapest. The result is capped to
// MaxResults.
func Rank(offers []Offer, maxPrice float64, directOnly bool) []Offer {
	filtered := make([]Offer, 0, len(offers))
	for _, o := range offers {
		if directOnly && o.Transfers > 0 {
			continue
		}
		if maxPrice > 0 && o.Price > maxPrice {
			continue
		}
		filtered = append(filtered, o)
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].Price < filtered[j].Price })
	filtered = promoteCheapestDirect(filtered)
	if len(filtered) > MaxResults {
		filtered = filtered[:MaxResults]
	}
	return filtered
}

// CheapestOverall is used when nothing passed the price filter — задача 47's
// "если ничего не нашлось дешевле лимита — показать самый дешёвый вариант".
// ok is false for an empty slice.
func CheapestOverall(offers []Offer) (Offer, bool) {
	if len(offers) == 0 {
		return Offer{}, false
	}
	best := offers[0]
	for _, o := range offers[1:] {
		if o.Price < best.Price {
			best = o
		}
	}
	return best, true
}

func promoteCheapestDirect(sorted []Offer) []Offer {
	if len(sorted) < 2 || sorted[0].Transfers == 0 {
		return sorted
	}
	directIdx := -1
	for i, o := range sorted {
		if o.Transfers == 0 {
			directIdx = i
			break
		}
	}
	if directIdx <= 1 {
		return sorted // no direct offer at all, or it's already in position 1 or 2
	}
	cheapest := sorted[0]
	direct := sorted[directIdx]
	if direct.Price > cheapest.Price*(1+directPromotionMargin) {
		return sorted // the direct option isn't close enough in price to promote
	}
	out := make([]Offer, 0, len(sorted))
	out = append(out, cheapest, direct)
	for i, o := range sorted {
		if i == 0 || i == directIdx {
			continue
		}
		out = append(out, o)
	}
	return out
}
