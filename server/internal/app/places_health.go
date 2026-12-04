package app

import (
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/twogis"
	"time"
)

type placesCounter interface {
	Count() (int, time.Time, error)
}

func configurePlaces(cfg *config.Config, ag *agent.Agent) placesCounter {
	finder := osmFinder(cfg)
	if cfg.TwoGISKey != "" {
		ag.SetPlaces(twogis.New(cfg.TwoGISKey))
	} else {
		ag.SetPlaces(finder)
	}
	return finder.Local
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
