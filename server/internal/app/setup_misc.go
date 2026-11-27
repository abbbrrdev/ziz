package app

import (
	"fmt"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/watch"
)

// setupWatchersElderHelpers wires three independent, small optional
// features — split out of setup() purely to keep main.go under the
// 500-line limit, not because they share any logic.
func setupWatchersElderHelpers(a *app, ag *agent.Agent, cfg *config.Config, usageStore *usage.Recorder) error {
	if cfg.Watchers {
		watchStore, err := watch.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("watchers: %w", err)
		}
		a.watches = watchStore
	}
	if cfg.Elder {
		elderStore, err := elder.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("elders: %w", err)
		}
		a.elders = elderStore
		ag.SetElders(elderStore)
	}
	if cfg.Helpers {
		helperStore, err := helpers.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return fmt.Errorf("helpers: %w", err)
		}
		a.helpers = helperStore
		a.helperMeal = helpers.NewMealClassifier(cloudPhotoLLM(cfg, usageStore))
		ag.SetHelperActions(newHelperManager(a))
	}
	return nil
}
