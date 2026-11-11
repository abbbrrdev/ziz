package app

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/voice"
)

// advanceTask runs Agent.Advance for one task and, if the model actually had
// something to say, sends it straight to the owner's chat — bypassing
// Handle/dispatch, since Advance already ran the full tool loop and decided
// the final wording itself (an empty reply here must stay silent, which
// feeding it back through Handle would not preserve). Reports whether
// anything was actually sent, so followup bookkeeping (close vs back off)
// can act on it — see tickFollowup.
func (a *app) advanceTask(ctx context.Context, d *dispatcher, taskID, event string) (sent bool) {
	reply, err := a.agent.Advance(ctx, taskID, event)
	if err != nil {
		a.log.Error("task advance", "id", taskID, "err", err)
		return false
	}
	t, err := a.tasks.Get(taskID)
	if err != nil {
		a.log.Error("task advance: lookup owner", "id", taskID, "err", err)
		return false
	}
	// Keep the live status Widget current even on a silent advance (most of
	// them are — see task_update) — the text reply below is only sent when
	// there's something to say, but the widget always reflects the plan.
	a.syncTaskStatusWidget(ctx, d.out, t)
	if reply == "" {
		return false
	}
	if err := d.out.Send(ctx, t.Owner, reply); err != nil {
		a.log.Warn("task advance: send", "id", taskID, "err", err)
		return false
	}
	return true
}

// watchTasks fires Agent.Advance on a schedule: NextCheck times that have
// passed (the task itself set these, via task_update) and deadlines that
// passed with nothing resolved (Advance is asked to tell the person honestly
// and suggest alternatives — see persona.go / docs/tasks/10-long-tasks.md).
func (a *app) watchTasks(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickTasks(ctx, d)
	}
}

// tickTasks is watchTasks' per-tick body, split out so tests can call it
// directly instead of waiting on the real one-minute ticker.
func (a *app) tickTasks(ctx context.Context, d *dispatcher) {
	now := a.now()
	for _, t := range a.tasks.Due(now) {
		switch {
		case t.IsFollowup():
			a.tickFollowup(ctx, d, t, now)
			continue
		case t.Kind == task.KindCallMe:
			a.tickCallMe(ctx, d, t, now)
			continue
		}
		if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.NextCheck = time.Time{} }); err != nil {
			a.log.Warn("task: clear next_check", "id", t.ID, "err", err)
		}
		a.advanceTask(ctx, d, t.ID, "наступило время проверки («"+t.Goal+"»)")
	}
	for _, t := range a.tasks.Overdue(now) {
		if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.DeadlineNotified = true }); err != nil {
			a.log.Warn("task: mark deadline notified", "id", t.ID, "err", err)
		}
		a.advanceTask(ctx, d, t.ID, "дедлайн прошёл без результата")
	}
}

// tickCallMe places the actual phone call for a call_me task once its
// NextCheck comes due — unlike a regular deal, the "event" worth running
// Advance on is the call ending (see the done callback below), not the time
// arriving: nobody needs to read anything until Ziz is actually on the line.
func (a *app) tickCallMe(ctx context.Context, d *dispatcher, t task.Task, now time.Time) {
	if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.NextCheck = time.Time{} }); err != nil {
		a.log.Warn("call_me: clear next_check", "id", t.ID, "err", err)
	}
	fail := func(reason string) { a.advanceTask(ctx, d, t.ID, "звонок не состоялся: "+reason) }
	if a.calls == nil {
		fail("звонки выключены на сервере")
		return
	}
	phone := a.store.User(t.Owner, 0).Phone
	if phone == "" {
		fail("нет сохранённого номера телефона")
		return
	}
	if !a.allowCall(t.Owner) {
		fail("дневной лимит звонков исчерпан")
		return
	}
	_, err := a.calls.Start(ctx, voice.Request{Owner: t.Owner, Phone: phone, Purpose: t.Goal, Ref: t.ID, CallMe: true},
		func(req voice.Request, res voice.Result) {
			if res.Status == "confirmed" && res.StartsAt != "" {
				a.scheduleCallEvent(ctx, req, res)
			}
			a.advanceTask(ctx, d, req.Ref, fmt.Sprintf("звонок тебе завершён: %s — %s", res.Status, res.Summary))
		})
	if err != nil {
		fail(err.Error())
		return
	}
	a.markCallSent(t.Owner)
}

// followupMaxBackoff caps how long a followup that keeps having nothing to
// say gets pushed out — a day is plenty; after maxAttempts it closes anyway.
const followupMaxBackoff = 24 * time.Hour

// followupBackoff is how long to wait before checking a silent followup
// again: 2h, 4h, 8h, … capped at a day.
func followupBackoff(attempts int) time.Duration {
	d := time.Hour << attempts
	if d > followupMaxBackoff || d <= 0 { // also guards the (unlikely) shift overflow
		d = followupMaxBackoff
	}
	return d
}

// nextQuietHoursEnd is the next 09:00 local time at or after local —
// docs/tasks/03-proactive.md's fixed quiet hours, 22:00–09:00.
func nextQuietHoursEnd(local time.Time) time.Time {
	end := time.Date(local.Year(), local.Month(), local.Day(), 9, 0, 0, 0, local.Location())
	if !end.After(local) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// tickFollowup is the followup-specific half of a Due tick: quiet
// hours, the opt-out flag and the daily limit all gate whether Ziz may
// speak up at all right now (docs/tasks/03-proactive.md's "не надоедает");
// none of them consume an attempt — they just push the check later.
// Once Advance actually runs: said something → done, once (never repeats
// the same nudge); said nothing → back off, or give up after MaxAttempts.
func (a *app) tickFollowup(ctx context.Context, d *dispatcher, t task.Task, now time.Time) {
	local := now.In(a.cfg.Location)
	u := a.store.User(t.Owner, 0)
	switch {
	case !u.ProactiveEnabled():
		a.rescheduleFollowup(t.ID, now.Add(time.Hour))
		return
	case mail.QuietHours(local):
		a.rescheduleFollowup(t.ID, nextQuietHoursEnd(local))
		return
	case !a.store.AllowProactive(t.Owner, local.Format(time.DateOnly), a.cfg.ProactiveMaxDay):
		a.rescheduleFollowup(t.ID, now.Add(time.Hour))
		return
	}

	if a.advanceTask(ctx, d, t.ID, "наступило время проверки") {
		_ = a.store.MarkProactiveSent(t.Owner, local.Format(time.DateOnly))
		if _, err := a.tasks.Done(t.ID, "сказал человеку"); err != nil {
			a.log.Warn("followup: mark done", "id", t.ID, "err", err)
		}
		return
	}

	attempts := t.Attempts + 1
	if attempts >= cmp.Or(t.MaxAttempts, 2) {
		if _, err := a.tasks.Cancel(t.ID, "не стал напоминать повторно"); err != nil {
			a.log.Warn("followup: drop", "id", t.ID, "err", err)
		}
		return
	}
	if _, err := a.tasks.Update(t.ID, func(x *task.Task) {
		x.Attempts = attempts
		x.NextCheck = now.Add(followupBackoff(attempts))
	}); err != nil {
		a.log.Warn("followup: reschedule", "id", t.ID, "err", err)
	}
}

func (a *app) rescheduleFollowup(id string, at time.Time) {
	if _, err := a.tasks.Update(id, func(x *task.Task) { x.NextCheck = at }); err != nil {
		a.log.Warn("followup: reschedule", "id", id, "err", err)
	}
}

