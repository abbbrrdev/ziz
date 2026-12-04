package osm

import (
	"encoding/json"
	"math"
)

// Geometry helpers for the offline reverse geocoder (geocode.go). Distances
// are computed on a local flat projection around the query point — fine for
// the ≤2 km radii used here.

const cellDeg = 0.005 // grid cell ≈ 550 m north–south, ≈ 350 m east–west at 51°N

type cell struct{ y, x int32 }

func cellOf(lat, lon float64) cell {
	return cell{int32(math.Floor(lat / cellDeg)), int32(math.Floor(lon / cellDeg))}
}

// ring is a closed or open line as flat [lon, lat, lon, lat…] pairs.
type ring []float32

// shape is a context object: a point, a line (street) or a polygon.
type shape struct {
	name, street, house string
	level               int // admin_level for districts
	lat, lon            float64
	lines               []ring // outer+inner rings of a polygon, or the parts of a street
	closed              bool   // lines are polygon rings
	minLat, minLon      float64
	maxLat, maxLon      float64
}

// parseGeometry reads a GeoJSON geometry into lines/rings and a centroid.
func parseGeometry(raw json.RawMessage) (s shape, ok bool) {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(raw, &g) != nil {
		return s, false
	}
	var depth int
	switch g.Type {
	case "Point":
		var c []float64
		if json.Unmarshal(g.Coordinates, &c) != nil || len(c) < 2 {
			return s, false
		}
		s.lat, s.lon = c[1], c[0]
		s.minLat, s.maxLat, s.minLon, s.maxLon = s.lat, s.lat, s.lon, s.lon
		return s, true
	case "LineString":
		depth = 1
	case "MultiLineString", "Polygon":
		depth, s.closed = 2, g.Type == "Polygon"
	case "MultiPolygon":
		depth, s.closed = 3, true
	default:
		return s, false
	}
	var lines [][][]float64
	switch depth {
	case 1:
		var l [][]float64
		if json.Unmarshal(g.Coordinates, &l) != nil {
			return s, false
		}
		lines = [][][]float64{l}
	case 2:
		if json.Unmarshal(g.Coordinates, &lines) != nil {
			return s, false
		}
	case 3:
		var polys [][][][]float64
		if json.Unmarshal(g.Coordinates, &polys) != nil {
			return s, false
		}
		for _, p := range polys {
			lines = append(lines, p...)
		}
	}
	s.minLat, s.minLon, s.maxLat, s.maxLon = 90, 180, -90, -180
	var sumLat, sumLon float64
	n := 0
	for _, l := range lines {
		r := make(ring, 0, 2*len(l))
		for _, c := range l {
			if len(c) < 2 {
				continue
			}
			r = append(r, float32(c[0]), float32(c[1]))
			sumLat, sumLon, n = sumLat+c[1], sumLon+c[0], n+1
			s.minLat, s.maxLat = min(s.minLat, c[1]), max(s.maxLat, c[1])
			s.minLon, s.maxLon = min(s.minLon, c[0]), max(s.maxLon, c[0])
		}
		if len(r) >= 4 {
			s.lines = append(s.lines, r)
		}
	}
	if n == 0 || len(s.lines) == 0 {
		return s, false
	}
	s.lat, s.lon = sumLat/float64(n), sumLon/float64(n)
	return s, true
}

// contains is the even-odd test over every ring (holes included).
func (s *shape) contains(lat, lon float64) bool {
	if !s.closed || lat < s.minLat || lat > s.maxLat || lon < s.minLon || lon > s.maxLon {
		return false
	}
	x, y := float32(lon), float32(lat)
	in := false
	for _, r := range s.lines {
		n := len(r) / 2
		for i, j := 0, n-1; i < n; j, i = i, i+1 {
			xi, yi, xj, yj := r[2*i], r[2*i+1], r[2*j], r[2*j+1]
			if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
				in = !in
			}
		}
	}
	return in
}

// distM is the distance in metres from the point to the shape: 0 inside a
// polygon, else to the nearest edge (or to the point itself).
func (s *shape) distM(lat, lon float64) float64 {
	if s.contains(lat, lon) {
		return 0
	}
	kx := 111320 * math.Cos(lat*math.Pi/180)
	const ky = 110540.0
	if len(s.lines) == 0 {
		return math.Hypot((s.lon-lon)*kx, (s.lat-lat)*ky)
	}
	best := math.Inf(1)
	for _, r := range s.lines {
		n := len(r) / 2
		for i := 1; i < n; i++ {
			ax, ay := (float64(r[2*i-2])-lon)*kx, (float64(r[2*i-1])-lat)*ky
			bx, by := (float64(r[2*i])-lon)*kx, (float64(r[2*i+1])-lat)*ky
			best = min(best, segDist(ax, ay, bx, by))
		}
	}
	return best
}

// segDist is the distance from the origin to segment a–b.
func segDist(ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = max(0, min(1, -(ax*dx+ay*dy)/l))
	}
	return math.Hypot(ax+t*dx, ay+t*dy)
}

// grid indexes shapes by the cells their bounding box covers.
type grid struct {
	shapes []shape
	cells  map[cell][]int32
}

func (g *grid) add(s shape) {
	if g.cells == nil {
		g.cells = map[cell][]int32{}
	}
	id := int32(len(g.shapes))
	g.shapes = append(g.shapes, s)
	lo, hi := cellOf(s.minLat, s.minLon), cellOf(s.maxLat, s.maxLon)
	if int(hi.y-lo.y+1)*int(hi.x-lo.x+1) > 400 { // a huge shape: index by its centre only
		lo, hi = cellOf(s.lat, s.lon), cellOf(s.lat, s.lon)
	}
	for y := lo.y; y <= hi.y; y++ {
		for x := lo.x; x <= hi.x; x++ {
			c := cell{y, x}
			g.cells[c] = append(g.cells[c], id)
		}
	}
}

// nearest returns the closest shape within maxM metres that passes keep.
func (g *grid) nearest(lat, lon, maxM float64, keep func(*shape) bool) (*shape, float64) {
	r := int32(math.Ceil(maxM/300)) + 1
	c := cellOf(lat, lon)
	var best *shape
	bestD := maxM
	seen := map[int32]bool{}
	for y := c.y - r; y <= c.y+r; y++ {
		for x := c.x - r; x <= c.x+r; x++ {
			for _, id := range g.cells[cell{y, x}] {
				if seen[id] {
					continue
				}
				seen[id] = true
				s := &g.shapes[id]
				if keep != nil && !keep(s) {
					continue
				}
				if d := s.distM(lat, lon); d <= bestD {
					best, bestD = s, d
				}
			}
		}
	}
	return best, bestD
}
