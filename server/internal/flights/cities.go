package flights

import "strings"

// city is one entry in the builtin directory — forms are every surface form
// (case-folded) a person might actually type or say for this place, across
// Russian (nominative/genitive/prepositional/instrumental, since a full
// declension engine is overkill for ~25 fixed names), Kazakh, English and
// historical names («Нур-Султан» for Astana).
type city struct {
	iata  string
	forms []string
}

// cities is задача 47's own list: KZ cities plus the popular foreign ones it
// named. Everything else falls through to ResolveCity's ok=false — the
// caller then either asks a clarifying question or, if the provider ever
// grows an autocomplete, tries that (not implemented — see flights.md).
var cities = []city{
	{"NQZ", []string{"астана", "астаны", "астану", "астане", "астаной", "нур-султан", "нурсултан", "нур-султана", "нурсултана", "astana", "nur-sultan"}},
	{"ALA", []string{"алматы", "алма-аты", "almaty"}},
	{"CIT", []string{"шымкент", "шымкента", "шымкенту", "шымкенте", "чимкент", "shymkent"}},
	{"AKX", []string{"актобе", "aktobe"}},
	{"GUW", []string{"атырау", "atyrau"}},
	{"SCO", []string{"актау", "aktau"}},
	{"KGF", []string{"караганда", "караганды", "караганде", "karaganda"}},
	{"PWQ", []string{"павлодар", "павлодара", "павлодаре", "pavlodar"}},
	{"UKK", []string{"усть-каменогорск", "усть-каменогорска", "усть-каменогорске", "oskemen", "ust-kamenogorsk"}},
	{"URA", []string{"уральск", "уральска", "уральске", "oral", "uralsk"}},
	{"KSN", []string{"костанай", "костаная", "костанае", "kostanay"}},
	{"PLX", []string{"семей", "семея", "семее", "семипалатинск", "semey"}},
	{"KZO", []string{"кызылорда", "кызылорды", "кызылорде", "kyzylorda"}},
	{"DMB", []string{"тараз", "тараза", "таразе", "taraz"}},
	{"TDK", []string{"талдыкорган", "талдыкоргана", "талдыкоргане", "taldykorgan"}},

	{"IST", []string{"стамбул", "стамбула", "стамбуле", "istanbul"}},
	{"DXB", []string{"дубай", "дубая", "дубае", "dubai"}},
	{"TAS", []string{"ташкент", "ташкента", "ташкенте", "tashkent"}},
	{"BKK", []string{"бангкок", "бангкока", "бангкоке", "bangkok"}},
	{"MOW", []string{"москва", "москвы", "москве", "moscow"}},
	{"TBS", []string{"тбилиси", "tbilisi"}},
	{"AYT", []string{"антал", "анталья", "антальи", "анталье", "antalya"}},
	{"PEK", []string{"пекин", "пекина", "пекине", "beijing"}},
	{"SEL", []string{"сеул", "сеула", "сеуле", "seoul"}},
	{"FRU", []string{"бишкек", "бишкека", "бишкеке", "bishkek"}},
}

var byForm = buildIndex()

func buildIndex() map[string]string {
	m := make(map[string]string, len(cities)*6)
	for _, c := range cities {
		for _, f := range c.forms {
			m[f] = c.iata
		}
		m[strings.ToLower(c.iata)] = c.iata
	}
	return m
}

// normalizeCity lowercases, drops surrounding punctuation/prepositions
// ("в ", "из ", "до ") and trims — the model is expected to have already
// pulled the city out as its own field, but a stray preposition surviving
// that extraction shouldn't break the match.
func normalizeCity(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{"в ", "во ", "из ", "до ", "на "} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimSpace(s)
	return s
}

// ResolveCity turns one city name/word (already separated from the rest of
// the sentence by the model — see agent tool schema) into an IATA code.
// A bare three-letter code already looks like IATA and is accepted as-is,
// uppercased, without needing a dictionary hit — задача 47's "для остального
// — автокомплит провайдера, если есть" (not implemented yet, see flights.md)
// means anything else just reports ok=false for the caller to ask again.
func ResolveCity(text string) (iata string, ok bool) {
	norm := normalizeCity(text)
	if norm == "" {
		return "", false
	}
	if iata, found := byForm[norm]; found {
		return iata, true
	}
	if len(norm) == 3 && isASCIILetters(norm) {
		return strings.ToUpper(norm), true
	}
	return "", false
}

func isASCIILetters(s string) bool {
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}
