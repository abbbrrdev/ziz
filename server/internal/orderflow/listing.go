package orderflow

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/rauan/ziz/internal/places"
)

// ListMax is how many branches one list shows; the rest are «ещё N».
const ListMax = 5

// ListOrder is every branch index in showing order: nearest first once the
// author shared a location, else grouped by district (in the order the
// districts first appear), places without a district last. district
// keeps only the branches of that district.
func ListOrder(branches []Branch, district string) []int {
	idx := make([]int, 0, len(branches))
	for i, b := range branches {
		if district == "" || sameDistrict(b.District, district) {
			idx = append(idx, i)
		}
	}
	if hasDistances(branches) {
		slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(distOrInf(branches[a]), distOrInf(branches[b])) })
		return idx
	}
	first := map[string]int{}
	for n, i := range idx {
		k := ChainKey(branches[i].District)
		if _, ok := first[k]; !ok && k != "" {
			first[k] = n
		}
	}
	rank := func(i int) int {
		if r, ok := first[ChainKey(branches[i].District)]; ok {
			return r
		}
		return len(idx)
	}
	slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(rank(a), rank(b)) })
	return idx
}

// Page is the branch indexes shown on page p of ListOrder and how many
// come after it.
func Page(branches []Branch, district string, p int) (shown []int, more int) {
	all := ListOrder(branches, district)
	from := min(max(p, 0)*ListMax, len(all))
	to := min(from+ListMax, len(all))
	return all[from:to], len(all) - to
}

// MatchDistrict finds the district of some branch named in text
// («Есиль», «в районе Есиль»); "" when none.
func MatchDistrict(branches []Branch, text string) string {
	t := ChainKey(text)
	if t == "" {
		return ""
	}
	for _, b := range branches {
		low := strings.ToLower(b.District)
		d := ChainKey(strings.TrimSuffix(strings.TrimPrefix(low, "район "), " ауданы"))
		if len(d) >= 5 {
			d = d[:len(d)-1] // «Сарыарке», «Есилю» — the stem is enough
		}
		if len(d) >= 3 && strings.Contains(t, d) {
			return b.District
		}
	}
	return ""
}

func sameDistrict(a, b string) bool { return a != "" && ChainKey(a) == ChainKey(b) }

func hasDistances(branches []Branch) bool {
	return slices.ContainsFunc(branches, func(b Branch) bool { return b.DistKm > 0 })
}

func distOrInf(b Branch) float64 {
	if b.DistKm > 0 {
		return b.DistKm
	}
	return 1e9
}

// WithDistances sets each branch's distance from (lat, lon); branches
// without coordinates stay unknown. The point itself is not kept.
func WithDistances(branches []Branch, lat, lon float64) []Branch {
	out := slices.Clone(branches)
	for i := range out {
		out[i].DistKm = 0
		if out[i].Lat != 0 || out[i].Lon != 0 {
			out[i].DistKm = max(places.DistKm(lat, lon, out[i].Lat, out[i].Lon), 0.01)
		}
	}
	return out
}

// Details is the rest of a branch's line after its label:
// «ТРЦ Хан Шатыр · 08:00–21:00 · +7705… · 1,2 км от вас».
func (b Branch) Details() string {
	var parts []string
	label := b.Label()
	if b.Landmark != "" && b.Landmark != label {
		parts = append(parts, b.Landmark)
	}
	if b.Address == "" && b.Landmark == "" && b.District != "" && b.District != label {
		parts = append(parts, b.District)
	}
	if b.Hours != "" {
		parts = append(parts, b.Hours)
	}
	if b.Phone != "" {
		parts = append(parts, b.Phone)
	} else {
		parts = append(parts, "телефона нет")
	}
	if b.DistKm > 0 {
		parts = append(parts, distText(b.DistKm)+" от вас")
	}
	return strings.Join(parts, " · ")
}

func distText(km float64) string {
	if km < 1 {
		return fmt.Sprintf("%d м", max(int(km*1000)/50*50, 50))
	}
	return strings.Replace(fmt.Sprintf("%.1f км", km), ".", ",", 1)
}

// List is what the branch message shows.
type List struct {
	Business, City, District string
	Branches                 []Branch
	Shown                    []int // indexes into Branches, in showing order
	More                     int   // branches after this page
	Private                  bool  // a private chat — offer to share the location
}

// Text is the chat message: «У Тәп-Тәтті в Астане 8 точек: 1) пр. Мангилик
// Ел 55 · ТРЦ … · 08:00–21:00 · +7705… … и ещё 3 … С какой забираете?»
func (l List) Text() string {
	var b strings.Builder
	b.WriteString(l.Header() + ":")
	for n, i := range l.Shown {
		br := l.Branches[i]
		fmt.Fprintf(&b, "\n%d) %s · %s", n+1, br.Label(), br.Details())
	}
	if l.More > 0 {
		hint := "напишите «ещё»"
		if l.District == "" && l.hasDistricts() {
			hint += " или район"
		}
		fmt.Fprintf(&b, "\nИ ещё %d — %s.", l.More, hint)
	}
	if l.Private && len(l.Branches) > 1 && !hasDistances(l.Branches) {
		b.WriteString("\nПришлите локацию — покажу ближайшую.")
	}
	if len(l.Branches) == 1 {
		b.WriteString("\nЗаказываем здесь?")
	} else {
		b.WriteString("\nС какой забираете?")
	}
	return b.String()
}

// Header is «У Тәп-Тәтті в Астане 8 точек» (with «, район Есиль — 2» when
// filtered).
func (l List) Header() string {
	where := ""
	if c := strings.TrimSpace(l.City); c != "" {
		where = " в " + cityIn(c)
	}
	h := fmt.Sprintf("У %s%s %s", l.Business, where, pointsWord(len(l.Branches)))
	if l.District != "" {
		h += fmt.Sprintf(", %s — %d", l.District, len(l.Shown)+l.More)
	}
	return h
}

func (l List) hasDistricts() bool {
	return slices.ContainsFunc(l.Branches, func(b Branch) bool { return b.District != "" })
}

// BranchesText is the first page of the branch list (see List).
func BranchesText(business, city string, branches []Branch) string {
	shown, more := Page(branches, "", 0)
	return List{Business: business, City: city, Branches: branches, Shown: shown, More: more}.Text()
}
