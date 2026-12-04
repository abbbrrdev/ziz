package chainsite

import (
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/places"
)

var (
	streetTypeRe = regexp.MustCompile(`(?i)(пр-т|пр\.|проспект|ул\.|улица|мкр\.?|микрорайон|бул\.|бульвар|шоссе|пер\.|переулок|даңғылы|көшесі|д\.|дом)`)
	numberRe     = regexp.MustCompile(`\d+[\p{L}]?(/\d+)?`)
)

// StreetKey is the comparable street of an address: no street type, no
// house number, Kazakh/Russian/Latin spellings folded —
// «проспект Мәңгілік Ел, 55» and «пр. Мангилик Ел» give the same key.
func StreetKey(addr string) string {
	s := streetTypeRe.ReplaceAllString(addr, " ")
	if loc := numberRe.FindStringIndex(s); loc != nil {
		s = s[:loc[0]] // the street ends where the house number starts
	}
	return orderflow.ChainKey(s)
}

// HasHouse reports whether an address has a house number.
func HasHouse(addr string) bool { return numberRe.MatchString(addr) }

// Match finds the site entry of a branch: the same phone first, else the
// only entry on the branch's street. ok=false when unsure.
func Match(entries []Entry, phone, address string) (Entry, bool) {
	if ph := places.Phone(phone); ph != "" {
		for _, e := range entries {
			for _, p := range e.Phones {
				if p == ph {
					return e, true
				}
			}
		}
	}
	key := StreetKey(address)
	if key == "" {
		return Entry{}, false
	}
	var hit []Entry
	for _, e := range entries {
		if e.Street == key {
			hit = append(hit, e)
		}
	}
	if len(hit) != 1 {
		return Entry{}, false
	}
	return hit[0], true
}

// Tidy shortens the site's address the way the list shows it:
// «проспект Мангилик Ел, д. 55» → «пр. Мангилик Ел 55».
func Tidy(addr string) string {
	loc := numberRe.FindStringIndex(addr)
	if loc == nil {
		return places.FormatAddress(addr, "")
	}
	street := strings.Trim(addr[:loc[0]], " ,")
	street = strings.TrimSuffix(strings.TrimSuffix(street, "д."), "дом")
	return places.FormatAddress(strings.Trim(street, " ,"), addr[loc[0]:loc[1]])
}
