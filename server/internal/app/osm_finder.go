package app

import (
	"path/filepath"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/osm"
)

// osmFinder searches the weekly OpenStreetMap extract (deploy/update-places.sh),
// falling back to public Overpass servers while there is none. Split out of
// main.go to keep that file under the 500-line limit (internal/lint).
func osmFinder(cfg *config.Config) osm.Finder {
	return osm.Finder{Local: osm.NewLocal(filepath.Join(cfg.DataDir, "places-kz.geojsonseq")), Overpass: osm.New()}
}
