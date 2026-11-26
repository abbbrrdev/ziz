package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/voice"
)

// «Повиси на линии» (задача 15), app side: the hold_for_me tool is wired to
// voice.StartHold here, and the call's progress events drive the hold deal's
// plan (→ live status widget) and the owner's chat.

// wireHold connects agent.SetHoldCaller to the voice service. Called from
// startWatchers once calls are known to be enabled.
func (a *app) wireHold(ctx context.Context, d *dispatcher, svc *voice.Service) {
	a.callcenters = loadCallcenters(a.cfg.DataDir, a.log)
	if len(a.callcenters) > 0 {
		a.log.Info("callcenters", "known", len(a.callcenters))
	}
	a.agent.SetHoldCaller(func(_ context.Context, owner string, r agent.HoldCallRequest) (string, error) {
		if !a.allowHold(owner) {
			return "", errors.New("[internal note — do not quote, reply in the user's language] daily \"hold for me\" limit exhausted — try tomorrow")
		}
		phone := r.Phone
		if phone == "" {
			cc, ok := findCallcenter(a.callcenters, r.Business)
			if !ok {
				return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] don't know the call center number for %q — find it via find_places or web search and pass phone explicitly", r.Business)
			}
			phone = cc.Phone
		}
		myPhone := a.store.User(owner, 0).Phone
		if myPhone == "" {
			return "", errors.New("[internal note — do not quote, reply in the user's language] no saved person's phone number — call set_my_phone")
		}
		// the call outlives the message that asked for it: the app's context
		target, err := svc.StartHold(ctx, voice.HoldRequest{
			Owner: owner, Business: r.Business, Phone: phone, Goal: r.Goal,
			MyPhone: myPhone, OnBehalf: r.OnBehalf, Ref: r.TaskID,
		}, func(req voice.HoldRequest, e voice.HoldEvent) { a.onHoldEvent(ctx, d, req, e) })
		if err != nil {
			return "", err
		}
		a.markHoldSent(owner)
		return target, nil
	})
}

func (a *app) allowHold(handle string) bool {
	return a.store.AllowHoldToday(handle, a.now().In(a.cfg.Location).Format(time.DateOnly), a.cfg.HoldPerDay)
}

func (a *app) markHoldSent(handle string) {
	if err := a.store.MarkHoldSent(handle, a.now().In(a.cfg.Location).Format(time.DateOnly)); err != nil {
		a.log.Warn("hold: mark sent", "handle", handle, "err", err)
	}
}

// onHoldEvent turns one hold progress event into plan/widget updates and —
// for the moments a person must not miss — a direct chat message. The final
// "done" event goes through Agent.Advance, so the model itself wraps up the
// deal and tells the person the outcome in its own words.
func (a *app) onHoldEvent(ctx context.Context, d *dispatcher, req voice.HoldRequest, e voice.HoldEvent) {
	if req.Ref == "" {
		return
	}
	switch e.Stage {
	case "answered":
		a.holdProgress(ctx, d, req.Ref, 1, "дозвонился, слушаю меню")
	case "menu":
		a.holdProgress(ctx, d, req.Ref, 1, "в меню нажал "+e.Detail)
	case "waiting":
		a.holdProgress(ctx, d, req.Ref, 2, fmt.Sprintf("в очереди уже %s", e.Waited))
	case "operator":
		a.holdProgress(ctx, d, req.Ref, 3, "оператор ответил")
		if err := d.out.Send(ctx, req.Owner, i18n.T(a.userLang(req.Owner), "hold.operator_answered", req.Business)); err != nil {
			a.log.Warn("hold: notify operator answered", "err", err)
		}
	case "bridged":
		a.holdProgress(ctx, d, req.Ref, 4, "соединил с оператором")
	case "done":
		if e.Waited > 0 {
			usageCtx := usage.With(context.Background(), req.Owner, usage.FeatureCalls)
			a.recordUsage(usageCtx, usage.Event{Provider: "zadarma", Model: "hold", Requests: 1, CallMinutes: e.Waited.Minutes()})
			a.recordUsage(usageCtx, usage.Event{Provider: "openai", Model: a.cfg.VoiceModel, Requests: 1, AudioSeconds: e.Waited.Seconds()})
		}
		a.advanceTask(ctx, d, req.Ref, fmt.Sprintf(
			"[internal note — do not quote, reply in the user's language] hold call at %q done: %s — %s (lasted %s). If connected — close the task via task_done; "+
				"if person_no_answer — apologize and suggest retry; otherwise say honestly what happened and suggest what's next",
			req.Business, e.Status, e.Detail, e.Waited))
	}
}

// holdProgress marks the first `done` plan steps finished, keeps the latest
// note, and refreshes the live status widget — all without waking the model
// (these are mechanical stage changes; the model only speaks at the end).
func (a *app) holdProgress(ctx context.Context, d *dispatcher, taskID string, doneSteps int, note string) {
	t, err := a.tasks.Update(taskID, func(t *task.Task) {
		for i := range t.Plan {
			t.Plan[i].Done = i < doneSteps
		}
		if note != "" {
			t.Notes = append(t.Notes, task.Note{At: a.now(), Text: note})
		}
	})
	if err != nil {
		a.log.Warn("hold: progress", "task", taskID, "err", err)
		return
	}
	a.syncTaskStatusWidget(ctx, d.out, t)
}
