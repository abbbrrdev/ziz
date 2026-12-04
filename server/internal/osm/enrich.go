package osm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// EnrichStats is what Enrich did, for the update script's log.
type EnrichStats struct {
	Places, HadAddress, House, Street, Landmark, District, NoAddress int
}

func (s EnrichStats) String() string {
	return fmt.Sprintf("мест %d: адрес был %d, дом по карте %d, только улица %d, без адреса %d; ориентир %d, район %d",
		s.Places, s.HadAddress, s.House, s.Street, s.NoAddress, s.Landmark, s.District)
}

// EnrichFile adds addresses to the places extract (deploy/update-places.sh):
// every place without addr:street gets the nearest building's street and
// number (or the nearest street), plus ziz:landmark and ziz:district.
// contextPath is the OSM context extract (buildings, streets, malls,
// districts). Only context near some place is kept in memory.
func EnrichFile(placesPath, contextPath, outPath string) (EnrichStats, error) {
	cells, err := placeCells(placesPath)
	if err != nil {
		return EnrichStats{}, err
	}
	g := &Geocoder{}
	if err := g.LoadFile(contextPath, cells); err != nil {
		return EnrichStats{}, err
	}
	in, err := os.Open(placesPath)
	if err != nil {
		return EnrichStats{}, err
	}
	defer in.Close()
	out, err := os.Create(outPath)
	if err != nil {
		return EnrichStats{}, err
	}
	w := bufio.NewWriter(out)
	st, err := g.Enrich(in, w)
	if err == nil {
		err = w.Flush()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return st, err
}

// placeCells is the set of grid cells around every place (±1 cell), so the
// context loader can skip buildings and streets far from any place.
func placeCells(path string) (map[cell]bool, error) {
	cells := map[cell]bool{}
	err := scanFeatures(path, func(raw map[string]json.RawMessage) {
		s, ok := parseGeometry(raw["geometry"])
		if !ok {
			return
		}
		c := cellOf(s.lat, s.lon)
		for dy := int32(-1); dy <= 1; dy++ {
			for dx := int32(-1); dx <= 1; dx++ {
				cells[cell{c.y + dy, c.x + dx}] = true
			}
		}
	})
	return cells, err
}

// LoadFile indexes a context geojsonseq; near limits it to those cells
// (nil keeps everything). Districts are kept regardless.
func (g *Geocoder) LoadFile(path string, near map[cell]bool) error {
	return scanFeatures(path, func(raw map[string]json.RawMessage) {
		s, ok := parseGeometry(raw["geometry"])
		if !ok {
			return
		}
		tags := stringTags(raw["properties"])
		if near != nil && tags["boundary"] == "" && !touches(s, near) {
			return
		}
		g.Add(tags, s)
	})
}

func touches(s shape, near map[cell]bool) bool {
	lo, hi := cellOf(s.minLat, s.minLon), cellOf(s.maxLat, s.maxLon)
	if int(hi.y-lo.y+1)*int(hi.x-lo.x+1) > 400 {
		return near[cellOf(s.lat, s.lon)]
	}
	for y := lo.y; y <= hi.y; y++ {
		for x := lo.x; x <= hi.x; x++ {
			if near[cell{y, x}] {
				return true
			}
		}
	}
	return false
}

// Enrich copies a places geojsonseq from r to w, adding address tags.
func (g *Geocoder) Enrich(r io.Reader, w io.Writer) (EnrichStats, error) {
	var st EnrichStats
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := bytes.TrimLeft(sc.Bytes(), "\x1e \t")
		if len(line) == 0 {
			continue
		}
		var feat map[string]json.RawMessage
		if json.Unmarshal(line, &feat) != nil {
			continue
		}
		var props map[string]any
		if json.Unmarshal(feat["properties"], &props) != nil || props == nil {
			continue
		}
		if s, ok := parseGeometry(feat["geometry"]); ok {
			g.enrichProps(props, s.lat, s.lon, &st)
			if b, err := json.Marshal(props); err == nil {
				feat["properties"] = b
			}
		}
		b, err := json.Marshal(feat)
		if err != nil {
			continue
		}
		if _, err := fmt.Fprintf(w, "\x1e%s\n", b); err != nil {
			return st, err
		}
	}
	return st, sc.Err()
}

func (g *Geocoder) enrichProps(props map[string]any, lat, lon float64, st *EnrichStats) {
	st.Places++
	str := func(k string) string { s, _ := props[k].(string); return strings.TrimSpace(s) }
	res := g.Lookup(lat, lon)
	switch {
	case str("addr:street") != "":
		st.HadAddress++
	case res.Street != "" && res.House != "":
		props["addr:street"], props["addr:housenumber"], props[TagAddrSource] = res.Street, res.House, "house"
		st.House++
	case res.Street != "":
		props["addr:street"], props[TagAddrSource] = res.Street, "street"
		st.Street++
	default:
		st.NoAddress++
	}
	name := strings.ToLower(str("name"))
	if res.Landmark != "" && !strings.Contains(strings.ToLower(res.Landmark), name) {
		props[TagLandmark] = res.Landmark
		st.Landmark++
	}
	if res.District != "" {
		props[TagDistrict] = res.District
		st.District++
	}
}

func scanFeatures(path string, fn func(map[string]json.RawMessage)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 256<<20) // a country boundary is one long line
	for sc.Scan() {
		line := bytes.TrimLeft(sc.Bytes(), "\x1e \t")
		if len(line) == 0 {
			continue
		}
		var feat map[string]json.RawMessage
		if json.Unmarshal(line, &feat) == nil {
			fn(feat)
		}
	}
	return sc.Err()
}

func stringTags(raw json.RawMessage) map[string]string {
	var props map[string]any
	_ = json.Unmarshal(raw, &props)
	tags := make(map[string]string, len(props))
	for k, v := range props {
		if s, ok := v.(string); ok {
			tags[k] = s
		}
	}
	return tags
}
