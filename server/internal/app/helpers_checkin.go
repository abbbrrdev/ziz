package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/usage"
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
// active meal-tracker helper, it gets first look at the photo. It only takes
// over when it is confident the photo is actually about food — the model's
// own {"is_food":...} signal from the one vision call, see
// internal/helpers.MealClassifier — and the caption is not an explicit
// request of another kind (a question, "где купить", "что это" and
// similar — see photoShopRequest/photoIdentityRequest). Otherwise it
// reports false without logging anything or replying, so photo_ingress.go
// falls back to the generic ZIZ_PHOTOS/ZIZ_PHOTO_SHOP classifier.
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
	lang := a.userLang(handle)
	if helpers.ConcernSignal(caption) {
		_ = r.Send(ctx, handle, fmt.Sprintf("[%s %s] %s", active.Icon, active.Name, helpers.SupportReply(lang)))
		return true
	}
	if captionRequestsSomethingElse(caption) {
		return false
	}
	est, err := a.helperMeal.Estimate(usage.With(ctx, handle, usage.FeaturePhoto), image, mime, caption)
	if err != nil {
		a.log.Warn("helpers: meal photo estimate", "owner", handle, "err", err)
		_ = r.Send(ctx, handle, fmt.Sprintf("[%s %s] %s", active.Icon, active.Name, i18n.T(lang, "helpers.photo_recognition_failed")))
		return true
	}
	if !est.IsFood {
		return false
	}
	now := a.now()
	if _, err := a.helpers.AddEntry(handle, active.ID, est.Note, false, now); err != nil {
		a.log.Warn("helpers: log meal entry", "owner", handle, "err", err)
	}
	text := fmt.Sprintf("[%s %s] %s", active.Icon, active.Name, i18n.T(lang, "helpers.logged_entry", est.Note))
	_ = r.Send(ctx, handle, text)
	_ = a.store.AppendHistory(handle, store.Turn{Role: "assistant", Text: text, At: now})
	return true
}

// mealTrackerActive reports whether owner has an active (non-paused) meal
// helper right now — used by photo.go's Product-kind ambiguity buttons
// (задача 38) to decide whether "Посчитать калории" is worth offering at
// all, without duplicating helperMealPhotoCheckIn's own classification call.
func mealTrackerActive(a *app, owner string) bool {
	if a.helpers == nil {
		return false
	}
	for _, h := range a.helpers.List(owner) {
		if h.Kind == helpers.Meal && !h.Paused {
			return true
		}
	}
	return false
}

// captionRequestsSomethingElse reports an explicit non-food request riding
// along with the photo — a question, or the same "где купить"/"что это"
// phrases photo_shop.go already recognizes — so the meal tracker steps
// aside even when the photo happens to contain food.
func captionRequestsSomethingElse(caption string) bool {
	caption = strings.TrimSpace(caption)
	if caption == "" {
		return false
	}
	if strings.Contains(caption, "?") {
		return true
	}
	return photoShopRequest(caption) || photoIdentityRequest(caption)
}
