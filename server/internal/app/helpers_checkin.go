package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/store"
)

// Elder mode already proved this exact split (store ops vs. the background
// process that writes first) keeps a feature's files small — see
// docs/architecture/helpers.md. This file is only the proactive side:
// scheduled check-ins and the one-shot meal-photo classification hook that
// internal/app/photo_ingress.go calls into.

// startHelpers starts only when ZIZ_HELPERS=on opened the helpers store.
func (a *app) startHelpers(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.helpers == nil {
		return
	}
	wg.Add(1)
	go func() { defer wg.Done(); a.watchHelperCheckins(ctx, d) }()
}

func (a *app) watchHelperCheckins(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickHelperCheckins(ctx, d)
	}
}

// tickHelperCheckins sends the next scheduled check-in for every due,
// non-paused helper, respecting quiet hours and the daily message cap
// (ZIZ_HELPERS_MAX_DAY) — same gates as birthdays/followups.
func (a *app) tickHelperCheckins(ctx context.Context, d *dispatcher) {
	now := a.now().In(a.cfg.Location)
	if mail.QuietHours(now) {
		return
	}
	today := now.Format(time.DateOnly)
	for _, h := range a.helpers.Due(now) {
		if !a.helpers.AllowDailyMessage(h.Owner, today, a.cfg.HelpersMaxDay) {
			continue
		}
		text := fmt.Sprintf("[%s %s] %s", h.Icon, h.Name, h.Instructions)
		if err := d.out.Send(ctx, h.Owner, text); err != nil {
			a.log.Warn("helpers: send check-in", "owner", h.Owner, "helper", h.ID, "err", err)
			continue
		}
		if err := a.helpers.MarkMessageSent(h.Owner, today); err != nil {
			a.log.Warn("helpers: mark message sent", "owner", h.Owner, "err", err)
		}
		if err := a.store.AppendHistory(h.Owner, store.Turn{Role: "assistant", Text: text, At: a.now()}); err != nil {
			a.log.Warn("helpers: save check-in history", "owner", h.Owner, "err", err)
		}
	}
}

// helperMealPhotoCheckIn is photo_ingress.go's hook: if the owner has an
// active meal-tracker helper, classify the photo once (never written to
// disk, see internal/helpers.MealClassifier), log the result and reply —
// all without the model ever seeing the raw image. Reports whether it
// handled the photo at all, so photo_ingress.go knows whether to fall back
// to the generic ZIZ_PHOTOS classifier.
func (a *app) helperMealPhotoCheckIn(ctx context.Context, r router, handle string, image []byte, mime, caption string) bool {
	if a.helpers == nil || a.helperMeal == nil {
		return false
	}
	var active helpers.Helper
	found := false
	for _, h := range a.helpers.List(handle) {
		if h.Kind == helpers.Meal && !h.Paused {
			active, found = h, true
			break
		}
	}
	if !found {
		return false
	}
	if helpers.ConcernSignal(caption) {
		_ = r.Send(ctx, handle, fmt.Sprintf("[%s %s] %s", active.Icon, active.Name, helpers.SupportReply("ru")))
		return true
	}
	est, err := a.helperMeal.Estimate(ctx, image, mime, caption)
	if err != nil {
		a.log.Warn("helpers: meal photo estimate", "owner", handle, "err", err)
		_ = r.Send(ctx, handle, fmt.Sprintf("[%s %s] Не получилось распознать фото — можешь написать пару слов текстом?", active.Icon, active.Name))
		return true
	}
	now := a.now()
	if _, err := a.helpers.AddEntry(handle, active.ID, est.Note, false, now); err != nil {
		a.log.Warn("helpers: log meal entry", "owner", handle, "err", err)
	}
	text := fmt.Sprintf("[%s %s] Записал: %s", active.Icon, active.Name, est.Note)
	_ = r.Send(ctx, handle, text)
	_ = a.store.AppendHistory(handle, store.Turn{Role: "assistant", Text: text, At: now})
	return true
}
