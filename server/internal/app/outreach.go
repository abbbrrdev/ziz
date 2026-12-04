package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/task"
)

// watchOutreach tells the person when a business hasn't answered in time.
func (a *app) watchOutreach(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickOutreach(ctx, d)
	}
}

// tickOutreach is watchOutreach's per-tick body, split out so tests can call
// it directly instead of waiting on the real 30-second ticker.
func (a *app) tickOutreach(ctx context.Context, d *dispatcher) {
	for _, t := range a.outreach.Stale() {
		if a.orderFlow != nil {
			if _, ok := a.orderFlow.store.ByThread(t.ID); ok {
				continue // order threads have their own reminder/escalation (order_flow_watch.go)
			}
		}
		a.log.Info("business silent", "chat", t.ID, "business", t.Business, "owner", t.Owner)
		event := fmt.Sprintf("заведение «%s» не отвечает уже %d мин (переписка %s, цель: %s)",
			t.Business, int(a.cfg.OutreachTimeout.Minutes()), t.ID, t.Purpose)
		if a.tasks == nil {
			d.dispatchSystem(t.Owner, t.Owner, fmt.Sprintf("[Система: %s. Коротко скажи мне и предложи: %s]", event, a.silentOptions()))
			continue
		}
		if tk, ok := a.tasks.FindByLink(task.LinkOutreach, t.ID); ok {
			a.advanceTask(ctx, d, tk.ID, event) // already part of a deal — let it decide (call, wait, tell the person)
			continue
		}
		// an ad-hoc booking, not tracked as a deal: a quiet one-shot
		// followup still gets it through quiet hours / the daily limit,
		// which the old direct dispatch below never respected.
		f, err := a.tasks.CreateFollowup(t.Owner, event+" — предложить позвонить или другое место", t.Purpose, a.now(), 1)
		if err != nil {
			a.log.Warn("followup: create for stale thread", "chat", t.ID, "err", err)
			d.dispatchSystem(t.Owner, t.Owner, fmt.Sprintf("[Система: %s. Коротко скажи мне и предложи: %s]", event, a.silentOptions()))
			continue
		}
		if err := a.tasks.AddLink(f.ID, task.LinkOutreach, t.ID); err != nil {
			a.log.Warn("followup: link stale thread", "id", f.ID, "chat", t.ID, "err", err)
		}
	}
}

func (a *app) silentOptions() string {
	if a.calls != nil {
		return "позвонить им (call_business, по номеру из переписки), подождать ещё или написать в другое место из найденных."
	}
	return "подождать ещё или написать в другое место из найденных."
}
