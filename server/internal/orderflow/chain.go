package orderflow

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/rauan/ziz/internal/places"
)

// translit folds Kazakh and Russian Cyrillic into the Latin spelling chains
// use on signs and sites, so «Тәп-Тәтті», «Тап-Татти» and «TapTatti» meet.
var translit = map[rune]string{
	'а': "a", 'ә': "a", 'б': "b", 'в': "v", 'г': "g", 'ғ': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "i", 'і': "i", 'к': "k", 'қ': "k", 'л': "l", 'м': "m", 'н': "n", 'ң': "n",
	'о': "o", 'ө': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ұ': "u", 'ү': "u", 'ф': "f",
	'х': "h", 'һ': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sh", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e",
	'ю': "yu", 'я': "ya",
}

// latinFold evens out Latin spellings of the same sound: «tatti»/«tati»,
// «kh»/«h», «y»/«i».
var latinFold = strings.NewReplacer("kh", "h", "w", "v", "y", "i", "q", "k", "j", "zh", "c", "k", "x", "ks")

// ChainKey is the comparable form of a chain name: lower-case Latin
// letters and digits only, doubled letters collapsed.
func ChainKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case translit[r] != "" || r == 'ъ' || r == 'ь':
			b.WriteString(translit[r])
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		}
	}
	s := latinFold.Replace(b.String())
	var out []byte
	for i := 0; i < len(s); i++ {
		if i > 0 && s[i] == s[i-1] {
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

// SameChain reports whether a place called placeName belongs to the chain
// known by any of names: the place's key contains a chain key (≥4
// letters, so «Тәп-Тәтті на Сарайшык» matches) or equals it.
func SameChain(placeName string, names ...string) bool {
	pk := ChainKey(placeName)
	if pk == "" {
		return false
	}
	for _, n := range names {
		k := ChainKey(n)
		if k == "" {
			continue
		}
		if pk == k || (len(k) >= 4 && strings.Contains(pk, k)) {
			return true
		}
	}
	return false
}

// Branches keeps the found places of the chain, one per address, in the
// order found; places without any phone are kept (the card says so).
func Branches(found []places.Place, names ...string) []Branch {
	seen := map[string]bool{}
	var out []Branch
	for _, p := range found {
		if !SameChain(p.Name, names...) {
			continue
		}
		key := ChainKey(p.Address)
		if key == "" {
			key = p.ID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		b := Branch{Name: strings.TrimSpace(p.Name), Address: strings.TrimSpace(p.Address), Hours: strings.TrimSpace(p.Hours), URL: p.URL}
		if wa := places.Phone(p.WhatsApp); wa != "" {
			b.Phone, b.WhatsApp = wa, true
		} else {
			for _, ph := range p.Phones {
				if ph = places.Phone(ph); ph != "" {
					b.Phone = ph
					break
				}
			}
		}
		out = append(out, b)
	}
	return out
}

// BranchesText is the chat message with every branch and the question:
// «У Тәп-Тәтті в Астане 4 точки: 1) Сарайшык 5 · 10:00–21:00 · +7… …»
func BranchesText(business, city string, branches []Branch) string {
	var b strings.Builder
	where := ""
	if c := strings.TrimSpace(city); c != "" {
		where = " в " + cityIn(c)
	}
	fmt.Fprintf(&b, "У %s%s %s:", business, where, pointsWord(len(branches)))
	for i, br := range branches {
		fmt.Fprintf(&b, "\n%d) %s", i+1, br.Label())
		if br.Hours != "" {
			b.WriteString(" · " + br.Hours)
		}
		if br.Phone != "" {
			b.WriteString(" · " + br.Phone)
		} else {
			b.WriteString(" · телефона нет")
		}
	}
	if len(branches) == 1 {
		b.WriteString("\nЗаказываем здесь?")
	} else {
		b.WriteString("\nС какой забираете?")
	}
	return b.String()
}

func pointsWord(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("%d точка", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("%d точки", n)
	}
	return fmt.Sprintf("%d точек", n)
}

// cityIn is the prepositional case for the cities Ziz knows by name.
func cityIn(city string) string {
	switch strings.ToLower(city) {
	case "астана":
		return "Астане"
	case "алматы":
		return "Алматы"
	case "шымкент":
		return "Шымкенте"
	case "караганда":
		return "Караганде"
	}
	return city
}
