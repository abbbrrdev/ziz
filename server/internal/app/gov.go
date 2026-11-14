package app

import (
	"context"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/store"
)

// startGovDocuments is separate from startWatchers so its goroutine does not
// enlarge the central server wiring. It uses the same quiet-hours, opt-out and
// daily cap as every other proactive reminder.
func (a *app) startGovDocuments(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.govDocs == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.watchGovDocuments(ctx, d)
	}()
}

func (a *app) watchGovDocuments(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickGovDocuments(ctx, d)
	}
}

func (a *app) tickGovDocuments(ctx context.Context, d *dispatcher) {
	if a.govDocs == nil {
		return
	}
	now := a.now()
	local := now.In(a.cfg.Location)
	for _, reminder := range a.govDocs.Due(local) {
		if !a.allowGovNudge(reminder.Document.Owner, local) {
			continue
		}
		text := agent.DocumentReminderText(reminder)
		if err := d.out.Send(ctx, reminder.Document.Owner, text); err != nil {
			a.log.Warn("gov: send reminder", "owner", reminder.Document.Owner, "err", err)
			continue
		}
		if err := a.govDocs.MarkReminded(reminder.Document.Owner, reminder.Document.Kind, reminder.Document.Plate, reminder.Lead, reminder.Document.ExpiresOn); err != nil {
			a.log.Warn("gov: mark reminder", "owner", reminder.Document.Owner, "err", err)
			continue
		}
		if err := a.store.MarkProactiveSent(reminder.Document.Owner, local.Format(time.DateOnly)); err != nil {
			a.log.Warn("gov: mark proactive sent", "owner", reminder.Document.Owner, "err", err)
		}
		if err := a.store.AppendHistory(reminder.Document.Owner, store.Turn{Role: "assistant", Text: text, At: now}); err != nil {
			a.log.Warn("gov: save reminder", "owner", reminder.Document.Owner, "err", err)
		}
	}
}

func (a *app) allowGovNudge(owner string, local time.Time) bool {
	u := a.store.User(owner, 0)
	if !u.ProactiveEnabled() || mail.QuietHours(local) {
		return false
	}
	return a.store.AllowProactive(owner, local.Format(time.DateOnly), a.cfg.ProactiveMaxDay)
}
