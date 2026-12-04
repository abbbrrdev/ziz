package osm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/places"
)

// Local searches the places extract written by deploy/update-places.sh
// (osmium export … -f geojsonseq -a type,id). The file is reloaded when it
// changes, so the weekly update needs no restart.
type Local struct {
	Path string

	mu     sync.Mutex
	mod    time.Time
	elems  []element
	loaded error
}

func NewLocal(path string) *Local { return &Local{Path: path} }

func (l *Local) Source() string { return "OpenStreetMap" }

// Count loads the file (if needed) and returns how many places it holds.
func (l *Local) Count() (int, time.Time, error) {
	elems, err := l.load()
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(elems), l.mod, err
}

func (l *Local) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]places.Place, error) {
	s, ok := parseQuery(query)
	if !ok {
		return nil, fmt.Errorf("osm: не понял, что искать в «%s»", query)
	}
	elems, err := l.load()
	if err != nil {
		return nil, err
	}
	m := s.matcher()
	km := float64(min(max(radius, 500), 30_000)) / 1000
	var hits []element
	for _, e := range elems {
		la, lo := e.point()
		if distKm(lat, lon, la, lo) <= km && m.match(e.Tags) {
			hits = append(hits, e)
		}
	}
	return rank(hits, lat, lon, limit), nil
}

func (l *Local) load() ([]element, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, err := os.Stat(l.Path)
	if err != nil {
		return nil, fmt.Errorf("нет выгрузки заведений %s (запусти deploy/update-places.sh): %w", l.Path, err)
	}
	if l.elems != nil && st.ModTime().Equal(l.mod) {
		return l.elems, nil
	}
	elems, err := readGeoJSONSeq(l.Path)
	if err != nil {
		if l.elems != nil { // a broken update must not take search down: keep the previous index
			return l.elems, nil
		}
		return nil, err
	}
	l.elems, l.mod = elems, st.ModTime()
	return elems, nil
}

func readGeoJSONSeq(path string) ([]element, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []element
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20) // a big polygon can be a long line
	for sc.Scan() {
		line := bytes.TrimLeft(sc.Bytes(), "\x1e \t")
		if len(line) == 0 {
			continue
		}
		var feat struct {
			Geometry struct {
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(line, &feat); err != nil {
			continue // skip a broken line rather than lose the whole index
		}
		e := element{Tags: map[string]string{}}
		for k, v := range feat.Properties {
			switch k {
			case "@type":
				e.Type, _ = v.(string)
			case "@id":
				if f, ok := v.(float64); ok {
					e.ID = int64(f)
				}
			default:
				if s, ok := v.(string); ok && !strings.HasPrefix(k, "@") {
					e.Tags[k] = s
				}
			}
		}
		if e.Tags["name"] == "" {
			continue
		}
		var ok bool
		if e.Lat, e.Lon, ok = centroid(feat.Geometry.Coordinates); !ok {
			continue
		}
		if e.Type == "area" { // osmium turns closed ways/relations into areas; link to the way
			e.Type = "way"
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("выгрузка заведений пустая: " + path)
	}
	return out, nil
}

// centroid averages every [lon, lat] pair in a GeoJSON coordinates array of
// any depth (Point, Polygon, MultiPolygon) — good enough for "where is it".
func centroid(raw json.RawMessage) (lat, lon float64, ok bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return 0, 0, false
	}
	var sumLat, sumLon float64
	n := 0
	var walk func(any)
	walk = func(x any) {
		arr, isArr := x.([]any)
		if !isArr || len(arr) == 0 {
			return
		}
		if lo, ok1 := arr[0].(float64); ok1 && len(arr) >= 2 {
			if la, ok2 := arr[1].(float64); ok2 {
				sumLat, sumLon, n = sumLat+la, sumLon+lo, n+1
				return
			}
		}
		for _, y := range arr {
			walk(y)
		}
	}
	walk(v)
	if n == 0 {
		return 0, 0, false
	}
	return sumLat / float64(n), sumLon / float64(n), true
}

// Finder searches the local extract and, if it is missing, public Overpass.
type Finder struct {
	Local    *Local
	Overpass *Client
}

func (f Finder) Source() string { return "OpenStreetMap" }

func (f Finder) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]places.Place, error) {
	res, err := f.Local.Search(ctx, query, lat, lon, radius, limit, now)
	if err == nil || f.Overpass == nil {
		return res, err
	}
	res, oerr := f.Overpass.Search(ctx, query, lat, lon, radius, limit, now)
	if oerr != nil {
		return nil, errors.Join(err, oerr)
	}
	if len(res) == 0 {
		return nil, errors.Join(err, errors.New("overpass: пустой ответ при недоступной локальной выгрузке; попробуйте веб-поиск"))
	}
	return res, nil
}
