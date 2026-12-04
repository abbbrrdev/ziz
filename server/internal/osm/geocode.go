package osm

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/places"
)

// Tags the offline geocoder (cmd/ziz-places, run by deploy/update-places.sh)
// writes into the places extract; Local reads them back into places.Place.
const (
	TagLandmark   = "ziz:landmark" // «ТРЦ Хан Шатыр»
	TagDistrict   = "ziz:district" // «район Есиль»
	TagAddrSource = "ziz:addr"     // "house" — nearest building, "street" — street only
)

// Search radii of the reverse geocoder, metres.
const (
	houseRadius    = 50
	streetRadius   = 150
	landmarkRadius = 150
	suburbRadius   = 2000
)

// Geocoder answers "what address is at this point" from a local OSM
// context extract: buildings with addresses, named streets, malls and
// business centres, districts. No network — it runs once a week offline.
type Geocoder struct {
	houses, streets, landmarks, suburbs grid
	districts                           []shape // admin polygons, few and large
}

// GeoResult is what is known around a point; any field may be empty.
type GeoResult struct {
	Street, House, Landmark, District string
}

var streetHighways = map[string]bool{
	"trunk": true, "primary": true, "secondary": true, "tertiary": true, "unclassified": true,
	"residential": true, "living_street": true, "pedestrian": true,
}

// Add classifies one context feature by its tags and indexes it.
func (g *Geocoder) Add(tags map[string]string, s shape) {
	name := cmp.Or(tags["name:ru"], tags["name"])
	if st, h := tags["addr:street"], tags["addr:housenumber"]; st != "" && h != "" {
		hs := s
		hs.street, hs.house = st, h
		g.houses.add(hs)
	}
	if name == "" {
		return
	}
	s.name = name
	switch {
	case streetHighways[tags["highway"]] && !s.closed && len(s.lines) > 0:
		g.streets.add(s)
	case tags["shop"] == "mall" || tags["amenity"] == "marketplace" || tags["landuse"] == "retail" ||
		tags["building"] == "retail" || tags["building"] == "commercial" || tags["building"] == "office":
		s.name = landmarkName(name, tags)
		g.landmarks.add(s)
	case tags["boundary"] == "administrative" && s.closed:
		if lvl, _ := strconv.Atoi(tags["admin_level"]); lvl >= 7 && lvl <= 10 {
			s.level = lvl
			g.districts = append(g.districts, s)
		}
	case tags["place"] == "suburb" || tags["place"] == "quarter" || tags["place"] == "neighbourhood":
		g.suburbs.add(s)
	}
}

// landmarkWords already say what the building is, so no prefix is added.
var landmarkWords = []string{"трц", "тц", "трк", "бц", "mall", "молл", "plaza", "плаза", "центр", "center", "centre",
	"рынок", "базар", "bazar", "сити", "city", "tower", "тауэр", "galleria"}

// landmarkName is «ТРЦ Хан Шатыр» / «БЦ Нурлы Тау» — what people say.
func landmarkName(name string, tags map[string]string) string {
	low := strings.ToLower(name)
	for _, w := range landmarkWords {
		if strings.Contains(low, w) {
			return name
		}
	}
	switch {
	case tags["shop"] == "mall":
		return "ТРЦ " + name
	case tags["amenity"] == "marketplace":
		return "рынок " + name
	case tags["building"] == "office":
		return "БЦ " + name
	case tags["building"] == "retail", tags["building"] == "commercial", tags["landuse"] == "retail":
		return "ТЦ " + name
	}
	return name
}

// Lookup: the building at/near the point (its street and number), else the
// nearest named street; the mall/business centre it is in or next to; the
// district (smallest admin area, else the nearest named suburb).
func (g *Geocoder) Lookup(lat, lon float64) GeoResult {
	var r GeoResult
	if h, _ := g.houses.nearest(lat, lon, houseRadius, nil); h != nil {
		r.Street, r.House = h.street, h.house
	} else if s, _ := g.streets.nearest(lat, lon, streetRadius, nil); s != nil {
		r.Street = s.name
	}
	if l, _ := g.landmarks.nearest(lat, lon, landmarkRadius, nil); l != nil {
		r.Landmark = l.name
	}
	best := 0
	for i := range g.districts {
		d := &g.districts[i]
		if d.level > best && d.contains(lat, lon) {
			r.District, best = districtName(d.name), d.level
		}
	}
	if r.District == "" {
		if s, _ := g.suburbs.nearest(lat, lon, suburbRadius, nil); s != nil {
			r.District = s.name
		}
	}
	return r
}

// districtName is «район Есиль» for a bare «Есиль» admin area.
func districtName(name string) string {
	low := strings.ToLower(name)
	if strings.Contains(low, "район") || strings.Contains(low, "аудан") || strings.Contains(low, "district") {
		return name
	}
	return "район " + name
}

// Address is the street line of r: «пр. Мангилик Ел 55» or «ул. Кенесары».
func (r GeoResult) Address() string { return places.FormatAddress(r.Street, r.House) }
