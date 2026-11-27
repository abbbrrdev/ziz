package app

import (
	"fmt"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/usage"
)

// setupSites wires internal/sites when ZIZ_SITES=on. Extracted out of
// newApp (main.go) — задача 50 needed a line there for ZIZ_BOARDGAMES and
// main.go was already at the repo's 500-line file limit; see CLAUDE.md
// "Новая функциональность — отдельный файл" (the same pattern main.go
// already uses for setupTicketonBooking).
func setupSites(a *app, ag *agent.Agent, cfg *config.Config, usageStore *usage.Recorder) error {
	if !cfg.Sites {
		return nil
	}
	siteStore, err := sites.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("sites: %w", err)
	}
	var localModel agent.LLM
	if cfg.LocalURL != "" && cfg.LocalModel != "" {
		lc := local.New(cfg.LocalURL, cfg.LocalModel)
		lc.APIKey, lc.NoThink = cfg.LocalKey, cfg.LocalNoThink
		localModel = usage.WrapModel(lc, usageStore, "local", cfg.LocalModel)
	}
	siteService := sites.NewService(siteStore, sites.NewFiller(cloudLLM(cfg, usageStore), localModel), cfg.PublicURL)
	siteService.SetPerUserLimit(cfg.SitesPerUser)
	siteService.SetUnlimitedOwners(cfg.SitesUnlimitedHandles)
	a.sites = siteService
	a.sitesRecovered = siteStore.RecoveredCorrupt()
	ag.SetSitesActions(siteService)
	return nil
}
