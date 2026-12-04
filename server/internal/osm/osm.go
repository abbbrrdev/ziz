// Package osm finds places in OpenStreetMap — free, open data (ODbL: show
// "© OpenStreetMap" when listing results).
//
// Main source is a local extract: deploy/update-places.sh downloads the
// Kazakhstan dump from Geofabrik once a week and cuts the places Ziz cares
// about (restaurants, cafes, barbers, car washes…) into
// data/places-kz.geojsonseq; Local searches it in memory. Public Overpass
// servers (Client) are only a fallback — they are often overloaded.
//
// Coverage in Kazakhstan is thinner than 2GIS: phones are often missing, so
// Ziz falls back to web search for the number.
package osm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/places"
)

// ---------- understanding the query ----------

// category maps word stems to an OSM tag (key = one of values) and a label.
type category struct {
	stems  []string
	key    string
	values []string
}

var categories = []category{
	{[]string{"кондитер", "торт", "пирожн", "сладост", "пекар", "булочн", "выпечк", "bakery", "baker", "confectionery", "cake", "pastry"}, "shop", []string{"bakery", "confectionery", "pastry"}},
	{[]string{"ресторан", "restaurant", "поесть", "поужин", "пообед"}, "amenity", []string{"restaurant"}},
	{[]string{"кафе", "cafe", "кофейн", "кофе", "coffee"}, "amenity", []string{"cafe"}},
	{[]string{"бар", "паб", "pub", "bar"}, "amenity", []string{"bar", "pub"}},
	{[]string{"фастфуд", "fast", "шаурм", "донер", "бургер"}, "amenity", []string{"fast_food"}},
	{[]string{"кальян", "hookah"}, "amenity", []string{"hookah_lounge"}},
	{[]string{"барбер", "barber", "парикмахер", "стрижк"}, "shop", []string{"hairdresser"}},
	{[]string{"салон", "маникюр", "ногт", "космет", "beauty"}, "shop", []string{"beauty"}},
	{[]string{"мойк", "автомойк", "wash"}, "amenity", []string{"car_wash"}},
	{[]string{"сто", "автосервис", "шиномонтаж"}, "shop", []string{"car_repair", "tyres"}},
	{[]string{"стоматолог", "зуб", "dentist"}, "amenity", []string{"dentist"}},
	{[]string{"фитнес", "спортзал", "зал", "gym", "fitness"}, "leisure", []string{"fitness_centre"}},
	{[]string{"баня", "сауна", "sauna"}, "leisure", []string{"sauna"}},
	{[]string{"гостиниц", "отел", "hotel"}, "tourism", []string{"hotel"}},
}

// food is used when only a cuisine is named («что-нибудь грузинское»).
var food = category{key: "amenity", values: []string{"restaurant", "cafe", "fast_food"}}

var cuisines = []struct {
	stems []string
	osm   string
	label string
}{
	{[]string{"грузин", "хинкал", "хачапур"}, "georgian", "грузинская"},
	{[]string{"итальян", "паст"}, "italian", "итальянская"},
	{[]string{"пицц"}, "pizza", "пицца"},
	{[]string{"япон", "суши", "ролл"}, "japanese|sushi", "японская"},
	{[]string{"корей"}, "korean", "корейская"},
	{[]string{"китай"}, "chinese", "китайская"},
	{[]string{"казах", "бешбармак"}, "kazakh", "казахская"},
	{[]string{"узбек", "плов"}, "uzbek", "узбекская"},
	{[]string{"турец", "турк"}, "turkish", "турецкая"},
	{[]string{"стейк", "мяс"}, "steak_house", "стейки"},
	{[]string{"бургер"}, "burger", "бургеры"},
	{[]string{"шаурм", "донер"}, "kebab|shawarma", "шаурма"},
}

var stopwords = map[string]bool{"в": true, "на": true, "и": true, "с": true, "рядом": true, "недалеко": true, "хороший": true,
	"хорошее": true, "лучший": true, "где": true, "кухня": true, "кухни": true, "кухней": true, "место": true, "заведение": true,
	"заказ": true, "заказу": true, "поблизости": true, "около": true, "возле": true, "центр": true, "центре": true, "сегодня": true, "вечером": true}

// spec is a parsed query: «грузинский ресторан на Кунаева» →
// category restaurant, cuisine georgian (or «грузинский» in the name), name/street «кунаева».
type spec struct {
	cats    []category
	cuisine []string // regex alternatives matched against cuisine and name
	name    []string // regex alternatives matched against name, brand and street
}

func parseQuery(query string) (spec, bool) {
	var s spec
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'а' && r <= 'я' || r == 'ё' || strings.ContainsRune("әғқңөұүһі", r))
	})
	for _, w := range words {
		matched := false
		for _, c := range categories {
			if hasStem(w, c.stems) {
				if !slices.ContainsFunc(s.cats, func(x category) bool { return x.key == c.key && slices.Equal(x.values, c.values) }) {
					s.cats = append(s.cats, c)
				}
				matched = true
			}
		}
		for _, cu := range cuisines {
			if hasStem(w, cu.stems) {
				// «грузинский» and «Хинкальная» both mean Georgian food: match the cuisine tag or the word in the name
				s.cuisine = append(s.cuisine, cu.osm, regexp.QuoteMeta(w))
				matched = true
			}
		}
		if !matched && !stopwords[w] && (len([]rune(w)) >= 3 || len(w) >= 2 && w[0] >= '0' && w[0] <= '9') {
			s.name = append(s.name, strings.Join(namePatterns(w), "|"))
		}
	}
	if len(s.cuisine) > 0 && len(s.cats) == 0 {
		s.cats = []category{food}
	}
	return s, len(s.cats) > 0 || len(s.name) > 0
}

func hasStem(w string, stems []string) bool {
	for _, s := range stems {
		if len([]rune(s)) <= 3 {
			if w == s { // "бар" must not match "барбер", "сто" — "стол"
				return true
			}
			continue
		}
		if strings.HasPrefix(w, s) {
			return true
		}
	}
	return false
}

var (
	cuisineKeys = []string{"cuisine", "name", "name:ru"}
	nameKeys    = []string{"name", "name:ru", "name:kk", "addr:street", "addr:housenumber", "brand"}
	kindKeys    = []string{"amenity", "shop", "leisure", "tourism"}
)

// matcher checks tags against a spec (for the local extract).
type matcher struct {
	cats    []category
	cuisine *regexp.Regexp
	nameRe  []*regexp.Regexp
}

func (s spec) matcher() matcher {
	m := matcher{cats: s.cats}
	if len(s.cuisine) > 0 {
		m.cuisine = regexp.MustCompile("(?i)" + strings.Join(s.cuisine, "|"))
	}
	for _, name := range s.name {
		m.nameRe = append(m.nameRe, regexp.MustCompile("(?i)"+name))
	}
	return m
}

func (m matcher) match(t map[string]string) bool {
	if t["name"] == "" {
		return false
	}
	if len(m.cats) > 0 {
		if !slices.ContainsFunc(m.cats, func(c category) bool { return slices.Contains(c.values, t[c.key]) }) {
			return false
		}
	} else if !slices.ContainsFunc(kindKeys, func(k string) bool { return t[k] != "" }) {
		return false
	}
	anyKey := func(re *regexp.Regexp, keys []string) bool {
		return slices.ContainsFunc(keys, func(k string) bool {
			return t[k] != "" && (re.MatchString(t[k]) || re.MatchString(cyrToLatin.Replace(strings.ToLower(t[k]))))
		})
	}
	if m.cuisine != nil && !anyKey(m.cuisine, cuisineKeys) {
		return false
	}
	for _, re := range m.nameRe {
		if !anyKey(re, nameKeys) {
			return false
		}
	}
	return true
}

// overpass renders a spec as Overpass QL.
func (s spec) overpass(lat, lon float64, radius int) string {
	extra := ""
	if len(s.cuisine) > 0 {
		extra += fmt.Sprintf(`[~"^(%s)$"~"%s",i]`, strings.Join(cuisineKeys, "|"), strings.Join(s.cuisine, "|"))
	}
	for _, name := range s.name {
		// Each word may occur in a different tag, including the address.
		extra += fmt.Sprintf(`[~"^(%s)$"~"%s",i]`, strings.Join(nameKeys, "|"), name)
	}
	var filters []string
	for _, c := range s.cats {
		if len(c.values) == 1 {
			filters = append(filters, fmt.Sprintf(`["%s"="%s"]`, c.key, c.values[0]))
		} else {
			filters = append(filters, fmt.Sprintf(`["%s"~"^(%s)$"]`, c.key, strings.Join(c.values, "|")))
		}
	}
	if len(filters) == 0 { // just a name, e.g. «Rumi»
		for _, k := range kindKeys {
			filters = append(filters, fmt.Sprintf(`["%s"]`, k))
		}
	}
	around := fmt.Sprintf("(around:%d,%g,%g)", radius, lat, lon)
	var b strings.Builder
	b.WriteString("[out:json][timeout:25];\n(\n")
	for _, f := range filters {
		fmt.Fprintf(&b, "  nwr%s%s%s[\"name\"];\n", around, f, extra)
	}
	b.WriteString(");\nout center tags 60;")
	return b.String()
}

// ---------- results ----------

type element struct {
	Type   string                      `json:"type"`
	ID     int64                       `json:"id"`
	Lat    float64                     `json:"lat"`
	Lon    float64                     `json:"lon"`
	Center *struct{ Lat, Lon float64 } `json:"center"`
	Tags   map[string]string           `json:"tags"`
}

func (e element) point() (float64, float64) {
	if e.Center != nil {
		return e.Center.Lat, e.Center.Lon
	}
	return e.Lat, e.Lon
}

func (e element) place() (places.Place, bool) {
	t := e.Tags
	name := cmp.Or(t["name:ru"], t["name"])
	if name == "" {
		return places.Place{}, false
	}
	p := places.Place{
		ID:      fmt.Sprintf("osm:%s/%d", e.Type, e.ID),
		Name:    name,
		Kind:    kind(t),
		Website: cmp.Or(t["website"], t["contact:website"], t["contact:instagram"]),
		Hours:   t["opening_hours"],
		URL:     fmt.Sprintf("https://www.openstreetmap.org/%s/%d", e.Type, e.ID),
	}
	p.Lat, p.Lon = e.point()
	if st := t["addr:street"]; st != "" {
		p.Address = places.FormatAddress(st, t["addr:housenumber"])
	}
	// ziz:* tags come from deploy/update-places.sh (cmd/ziz-places geocode):
	// the mall/office the place is in, and the city district.
	p.Landmark, p.District = t[TagLandmark], t[TagDistrict]
	for _, k := range []string{"phone", "contact:phone", "contact:mobile", "mobile"} {
		for v := range strings.SplitSeq(t[k], ";") {
			if ph := places.Phone(v); ph != "" && !slices.Contains(p.Phones, ph) {
				p.Phones = append(p.Phones, ph)
			}
		}
	}
	p.WhatsApp = places.Phone(t["contact:whatsapp"])
	return p, true
}

// rank puts places with a phone first (Ziz can book them), then the nearest.
func rank(elems []element, lat, lon float64, limit int) []places.Place {
	type ranked struct {
		p    places.Place
		dist float64
	}
	var out []ranked
	for _, e := range elems {
		if p, ok := e.place(); ok {
			out = append(out, ranked{p, distKm(lat, lon, p.Lat, p.Lon)})
		}
	}
	slices.SortStableFunc(out, func(a, b ranked) int {
		ca, cb := len(a.p.Phones) > 0 || a.p.WhatsApp != "", len(b.p.Phones) > 0 || b.p.WhatsApp != ""
		if ca != cb {
			if ca {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.dist, b.dist)
	})
	res := make([]places.Place, 0, min(len(out), limit))
	for _, r := range out[:min(len(out), max(limit, 1))] {
		res = append(res, r.p)
	}
	return res
}

var labels = map[string]string{
	"restaurant": "ресторан", "cafe": "кафе", "bar": "бар", "pub": "паб", "fast_food": "фастфуд",
	"hookah_lounge": "кальянная", "hairdresser": "парикмахерская", "beauty": "салон красоты",
	"car_wash": "автомойка", "car_repair": "автосервис", "tyres": "шиномонтаж", "dentist": "стоматология",
	"fitness_centre": "фитнес", "sauna": "сауна", "hotel": "гостиница",
	"bakery": "пекарня", "confectionery": "кондитерская", "pastry": "кондитерская",
}

func kind(t map[string]string) string {
	k := cmp.Or(labels[t["amenity"]], labels[t["shop"]], labels[t["leisure"]], labels[t["tourism"]])
	if c := t["cuisine"]; c != "" {
		var cs []string
		for v := range strings.SplitSeq(c, ";") {
			label := v
			for _, cu := range cuisines {
				if slices.Contains(strings.Split(cu.osm, "|"), v) {
					label = cu.label
				}
			}
			cs = append(cs, label)
		}
		k = strings.TrimPrefix(k+", кухня: "+strings.Join(cs, ", "), ", ")
	}
	return k
}

func distKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// ---------- Overpass (fallback) ----------

type Client struct {
	// URLs are public Overpass mirrors, tried in order: free servers are often
	// overloaded (502/504/429), so a failure moves on to the next one.
	URLs      []string
	UserAgent string
	HTTP      *http.Client
}

func New() *Client {
	return &Client{
		URLs: []string{
			"https://overpass-api.de/api/interpreter",
			"https://overpass.private.coffee/api/interpreter",
			"https://maps.mail.ru/osm/tools/overpass/api/interpreter",
			"https://overpass.kumi.systems/api/interpreter",
		},
		UserAgent: "Ziz/0.5 (personal assistant bot; +https://github.com/abbbrrdev/ziz)",
		HTTP:      &http.Client{Timeout: 12 * time.Second},
	}
}

func (c *Client) Source() string { return "OpenStreetMap" }

// Search implements places.Finder.
func (c *Client) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]places.Place, error) {
	s, ok := parseQuery(query)
	if !ok {
		return nil, fmt.Errorf("osm: не понял, что искать в «%s»", query)
	}
	q := s.overpass(lat, lon, min(max(radius, 500), 30_000))
	if len(c.URLs) == 0 {
		return nil, errors.New("overpass: нет адресов серверов")
	}
	var raw struct {
		Elements []element `json:"elements"`
	}
	var errs []error
	for _, u := range c.URLs {
		body, err := c.post(ctx, u, q)
		if err == nil {
			err = json.Unmarshal(body, &raw) // an overloaded mirror may answer 200 with an HTML error page
		}
		if err == nil {
			errs = nil
			break
		}
		errs = append(errs, fmt.Errorf("%s: %w", hostOf(u), err))
		if ctx.Err() != nil {
			break
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("overpass: все зеркала недоступны: %w", errors.Join(errs...))
	}
	return rank(raw.Elements, lat, lon, limit), nil
}

func (c *Client) post(ctx context.Context, u, q string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(url.Values{"data": {q}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	return body, nil
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return u
}
