package app

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/chainsite"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/osm"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/twogis"
)

type placesCounter interface {
	Count() (int, time.Time, error)
}

// placesSetup is the free OSM directory plus the metered 2GIS fallback
// (nil without ZIZ_2GIS_KEY); app keeps it as placesIndex.
type placesSetup struct {
	*osm.Local
	osm    osm.Finder
	twogis *twogis.Metered
}

// TwoGISRequestsMonth feeds /healthz/details.
func (p placesSetup) TwoGISRequestsMonth() int { return p.twogis.RequestsMonth() }

// finder is OSM first; 2GIS only when OSM fails or finds nothing.
func (p placesSetup) finder() places.Finder {
	if p.twogis == nil {
		return p.osm
	}
	return places.Fallback{Primary: p.osm, Secondary: p.twogis}
}

// configurePlaces: free sources first. 2GIS (a demo key, ZIZ_2GIS_KEY) is
// only a last resort, cached 7 days and capped by ZIZ_2GIS_MONTHLY_LIMIT.
func configurePlaces(cfg *config.Config, ag *agent.Agent, log *slog.Logger) placesCounter {
	p := placesSetup{osm: osmFinder(cfg)}
	p.Local = p.osm.Local
	p.twogis = twogis.NewMetered(cfg.TwoGISKey, filepath.Join(cfg.DataDir, "twogis-cache.json"), cfg.SecretKey, cfg.TwoGISLimit, log)
	ag.SetPlaces(p.finder())
	var fallback places.Finder
	if p.twogis != nil {
		fallback = p.twogis
	}
	ag.SetBranchAddressSources(chainsite.New(filepath.Join(cfg.DataDir, "chainsites.json")), fallback)
	return p
}

// placeFinder is what other features (meetups) search with.
func (a *app) placeFinder() places.Finder {
	if p, ok := a.placesIndex.(placesSetup); ok {
		return p.finder()
	}
	return osmFinder(a.cfg)
}

// warnEmptyPlacesIndex makes missing server provisioning visible at startup.
func (a *app) warnEmptyPlacesIndex() {
	if a.placesIndex == nil {
		return
	}
	count, _, err := a.placesIndex.Count()
	if err != nil || count == 0 {
		a.log.Warn("справочник мест пуст", "error", err, "places_count", count)
	}
}
