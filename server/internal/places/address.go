package places

import (
	"math"
	"strings"
)

// streetWords shortens the street type the way people write it on signs:
// «проспект Мангилик Ел» → «пр. Мангилик Ел».
var streetWords = []struct{ long, short string }{
	{"проспект", "пр."}, {"улица", "ул."}, {"бульвар", "бул."}, {"переулок", "пер."},
	{"шоссе", "ш."}, {"микрорайон", "мкр"}, {"площадь", "пл."}, {"набережная", "наб."},
}

// FormatAddress is «пр. Мангилик Ел 55» from OSM's addr:street and
// addr:housenumber (either may be empty).
func FormatAddress(street, house string) string {
	street = strings.Join(strings.Fields(street), " ")
	for _, w := range streetWords {
		lower := strings.ToLower(street)
		switch {
		case strings.HasPrefix(lower, w.long+" "):
			street = w.short + " " + street[len(w.long)+1:]
		case strings.HasSuffix(lower, " "+w.long):
			street = w.short + " " + street[:len(street)-len(w.long)-1]
		default:
			continue
		}
		break
	}
	return strings.TrimSpace(street + " " + strings.TrimSpace(house))
}

// DistKm is the great-circle distance between two points in kilometres.
func DistKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := (lat2-lat1)*math.Pi/180, (lon2-lon1)*math.Pi/180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}
