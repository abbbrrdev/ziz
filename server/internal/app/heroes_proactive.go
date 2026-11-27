package app

import (
	"context"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/i18n"
)

const heroesProactiveInterval = 15 * time.Minute
const heroesProactiveTimeout = time.Minute

// startHeroesProactive writes hero messages and optionally sends push notifications.
func (a *app) startHeroesProactive(ctx context.Context, wg *sync.WaitGroup) {
	if a.mobile == nil || a.mobile.heroes == nil || a.mobile.heroesLLM == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(heroesProactiveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.runHeroesProactive(ctx)
			}
		}
	}()
}

func (a *app) runHeroesProactive(ctx context.Context) {
	if a.mobile == nil || a.mobile.heroes == nil || a.mobile.heroesLLM == nil {
		return
	}
	store := a.mobile.heroes
	engine := heroes.NewEngine(store, a.mobile.heroesLLM)
	for _, pair := range store.Candidates() {
		if ctx.Err() != nil {
			return
		}
		ok, err := store.AllowInitiative(pair.Viewer, pair.HeroID, pair.LastUserAt)
		if err != nil || !ok {
			continue
		}
		requestCtx, cancel := context.WithTimeout(ctx, heroesProactiveTimeout)
		reply, err := engine.Initiative(requestCtx, pair.Viewer, pair.HeroID)
		if err == nil && requestCtx.Err() == nil {
			committed, commitErr := store.CommitInitiative(pair.Viewer, pair.HeroID, pair.LastUserAt, reply)
			if committed && commitErr == nil && a.mobile.pushMgr != nil && heroStillCandidate(store, pair) && requestCtx.Err() == nil {
				_, _ = a.mobile.pushMgr.NotifyChat(requestCtx, pair.Viewer, reply, i18n.T(a.userLang(pair.Viewer), "push.fallback_body"), "hero-"+pair.HeroID)
			}
		}
		cancel()
	}
}

func heroStillCandidate(store *heroes.Store, original heroes.Pair) bool {
	for _, p := range store.Candidates() {
		if p.Viewer == original.Viewer && p.HeroID == original.HeroID && p.LastUserAt.Equal(original.LastUserAt) {
			return true
		}
	}
	return false
}
