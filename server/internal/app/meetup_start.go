package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/meetup"
)

// startMeetups only enables the group tools when persistent storage and the
// group channel exist. The ticker shares the application's lifecycle.
func (a *app) startMeetups(ctx context.Context, groups *groupManager, wg *sync.WaitGroup) error {
	if !a.cfg.Meetup {
		return nil
	}
	if groups == nil {
		return errors.New("group messaging is disabled")
	}
	st, err := meetup.Open(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		return err
	}
	a.meetup = newMeetupManager(a, st, groups)
	a.agent.SetMeetupActions(a.meetup)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				a.meetup.tick(ctx, now)
			}
		}
	}()
	return nil
}
