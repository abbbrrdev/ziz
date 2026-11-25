package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/voice"
)

// Elder mode (задача 19): wiring that needs the dispatcher and the phone
// service, so it lives in app rather than internal/agent or internal/voice.
// See docs/architecture/elder.md.

// elderDailySummaryTime is a fixed local time, like mail's quiet hours —
// not worth a separate env knob for a once-a-day digest.
const elderDailySummaryTime = "21:00"

// startElders starts only when ZIZ_ELDER=on opened the elder store:
// scheduled reminder calls, two-miss escalation (and three-miss pause) to
// helpers, and a daily summary. It is separate from startWatchers so that
// stays small.
func (a *app) startElders(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.elders == nil {
		return
	}
	wg.Add(1)
	go func() { defer wg.Done(); a.watchElderReminders(ctx, d) }()
	wg.Add(1)
	go func() { defer wg.Done(); a.watchElderDailySummary(ctx, d) }()
}

// allowElderCall/markElderCallSent enforce ZIZ_ELDER_CALLS_MAX_DAY — a cap
// on outbound calls Ziz places TO one elder per day (reminders + the
// consent call), separate from ZIZ_CALLS_USER_MAX_DAY (calls placed FOR a
// person). Keyed by her phone, which doubles as her store handle.
func (a *app) allowElderCall(phone string) bool {
	return a.store.AllowCallToday(phone, a.now().In(a.cfg.Location).Format(time.DateOnly), a.cfg.ElderCallsMaxDay)
}

func (a *app) markElderCallSent(phone string) {
	if err := a.store.MarkCallSent(phone, a.now().In(a.cfg.Location).Format(time.DateOnly)); err != nil {
		a.log.Warn("elder: mark call sent", "phone", phone, "err", err)
	}
}

func (a *app) watchElderReminders(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickElderReminders(ctx, d)
	}
}

func (a *app) tickElderReminders(ctx context.Context, d *dispatcher) {
	if a.calls == nil {
		return // no telephony configured — a reminder call can't be placed
	}
	now := a.now().In(a.cfg.Location)
	if elder.InQuietHours(now.Format("15:04")) {
		return // belt and suspenders: elder.Store.Due already enforces this
	}
	for _, due := range a.elders.Due(now) {
		e, rem := due.Elder, due.Reminder
		if !a.allowElderCall(e.Phone) {
			a.log.Warn("elder: daily call limit reached, skipping reminder", "phone", e.Phone, "reminder", rem.ID)
			continue
		}
		_, err := a.calls.Start(ctx, voice.Request{Owner: e.Phone, Phone: e.Phone, ElderReminder: rem.Text, Elder: e},
			func(_ voice.Request, res voice.Result) { a.onElderReminderDone(ctx, d, e, rem, res, now) })
		if err != nil {
			a.log.Warn("elder: place reminder call", "phone", e.Phone, "err", err)
			continue
		}
		a.markElderCallSent(e.Phone)
	}
}

func (a *app) onElderReminderDone(ctx context.Context, d *dispatcher, e elder.Elder, rem elder.Reminder, res voice.Result, now time.Time) {
	if res.Status != "no_answer" && res.Status != "failed" {
		if err := a.elders.MarkReminderCalled(e.Phone, rem.ID, now); err != nil {
			a.log.Warn("elder: mark reminder called", "phone", e.Phone, "err", err)
		}
		if e.ConsentDigest {
			text := fmt.Sprintf("☎️ Напомнил(а) %s: «%s».", e.Name, rem.Text)
			if res.Summary != "" {
				text += " " + res.Summary
			}
			a.tellElderHelpers(ctx, d, elder.Helpers(e), text)
		}
		return
	}
	n, pausedNow, err := a.elders.MissedCall(e.Phone, rem.ID, now)
	if err != nil {
		a.log.Warn("elder: mark missed", "phone", e.Phone, "err", err)
		return
	}
	// Both are safety signals, not routine summaries — sent regardless of
	// ConsentDigest. A pause only ever follows the second escalation, so
	// the two never fire for the same call.
	switch {
	case pausedNow:
		a.tellElderHelpers(ctx, d, elder.Helpers(e), fmt.Sprintf(
			"⏸ Поставил напоминание «%s» для %s на паузу — три дня подряд не отвечает. Проверьте, всё ли в порядке; "+
				"включить снова — скажите (elder_schedule_resume).", rem.Text, e.Name))
	case n == 2:
		a.tellElderHelpers(ctx, d, elder.Helpers(e), fmt.Sprintf(
			"☎️ %s не берёт трубку уже два раза подряд (последнее напоминание: «%s»). Пожалуйста, проверьте, всё ли в порядке.", e.Name, rem.Text))
	}
}

func (a *app) watchElderDailySummary(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	lastSent := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := a.now().In(a.cfg.Location)
		today := now.Format(time.DateOnly)
		if now.Format("15:04") != elderDailySummaryTime || today == lastSent {
			continue
		}
		lastSent = today
		a.tickElderDailySummary(ctx, d, now)
	}
}

func (a *app) tickElderDailySummary(ctx context.Context, d *dispatcher, now time.Time) {
	for _, sum := range a.elders.DailySummaries(now) {
		a.tellElderHelpers(ctx, d, elder.Helpers(sum.Elder), elderDailySummaryText(sum))
	}
}

func elderDailySummaryText(sum elder.DailySummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📋 Итог дня — %s:", sum.Elder.Name)
	for _, rs := range sum.Reminders {
		mark := "✅"
		if rs.Missed > 0 {
			mark = "❌ не ответила(л)"
		}
		fmt.Fprintf(&b, "\n%s %s", mark, rs.Reminder.Text)
	}
	return b.String()
}

// reportElderIncomingCall replaces the normal per-person "just finished
// your call" note (onIncomingCall, calls.go) for an elder: she has no chat
// of her own to write into — her helpers get the short report instead, and
// only with elder.AreaDigest consent.
func (a *app) reportElderIncomingCall(d *dispatcher, e elder.Elder, r voice.IncomingResult) {
	if !e.ConsentDigest {
		return
	}
	text := fmt.Sprintf("📞 %s позвонила(ал) Ziz (%s).", e.Name, r.Duration)
	if r.Summary != "" {
		text += " " + r.Summary
	}
	a.tellElderHelpers(context.Background(), d, elder.Helpers(e), text)
}

// tellElderHelpers sends a short, already-composed message straight to each
// helper's own chat (no model call) and logs it to their history, mirroring
// how startBirthdays delivers a reminder.
func (a *app) tellElderHelpers(ctx context.Context, d *dispatcher, to []string, text string) {
	for _, h := range to {
		if err := d.out.Send(ctx, h, text); err != nil {
			a.log.Warn("elder: notify helper", "helper", h, "err", err)
			continue
		}
		if err := a.store.AppendHistory(h, store.Turn{Role: "assistant", Text: text, At: a.now()}); err != nil {
			a.log.Warn("elder: save helper history", "helper", h, "err", err)
		}
	}
}

// elderNotifier adapts tellElderHelpers to agent.HelperNotifier, for the
// deterministic fraud/emergency short-circuits, call_relative and
// elder_revoke in internal/agent/elder.go.
func (a *app) elderNotifier(d *dispatcher) agent.HelperNotifier {
	return func(ctx context.Context, to []string, text string) error {
		a.tellElderHelpers(ctx, d, to, text)
		return nil
	}
}

// elderConsentCaller adapts the one-off outbound consent call
// (elder_add, elder_recheck_consent) to agent's callback signature: it
// asks all three consent areas every time, so it also serves as "ask
// again" after elder_reports_off or a revoke.
func (a *app) elderConsentCaller(d *dispatcher) func(context.Context, elder.Elder) error {
	return func(ctx context.Context, e elder.Elder) error {
		if a.calls == nil {
			return errors.New("[internal note — do not quote, reply in the user's language] calls are disabled — ZIZ_CALLS, ZIZ_SIP_USER and ZIZ_SIP_PASSWORD required")
		}
		now := a.now().In(a.cfg.Location)
		if elder.InQuietHours(now.Format("15:04")) {
			return errors.New("[internal note — do not quote, reply in the user's language] quiet hours now (22:00–08:00) — try calling after 08:00")
		}
		if !a.allowElderCall(e.Phone) {
			return errors.New("[internal note — do not quote, reply in the user's language] daily call limit to her exhausted — try tomorrow")
		}
		helperName := "ваш близкий"
		if len(e.Helpers) > 0 && e.Helpers[0].Name != "" {
			helperName = e.Helpers[0].Name
		}
		_, err := a.calls.Start(ctx, voice.Request{Phone: e.Phone, ElderConsent: true, ElderHelper: helperName, Elder: e},
			func(_ voice.Request, res voice.Result) { a.onElderConsentDone(context.Background(), d, e, res) })
		if err != nil {
			return err
		}
		a.markElderCallSent(e.Phone)
		return nil
	}
}

func (a *app) onElderConsentDone(ctx context.Context, d *dispatcher, e elder.Elder, res voice.Result) {
	if len(res.ConsentAnswers) == 0 {
		a.tellElderHelpers(ctx, d, elder.Helpers(e),
			fmt.Sprintf("Не получилось спросить согласие %s (%s) — попробуй позвонить ещё раз позже.", e.Name, res.Status))
		return
	}
	var said []string
	for _, area := range []string{elder.AreaHelp, elder.AreaAlerts, elder.AreaDigest} {
		consent, asked := res.ConsentAnswers[area]
		if !asked {
			continue
		}
		if err := a.elders.SetConsentArea(e.Phone, area, consent, a.now()); err != nil {
			a.log.Warn("elder: set consent", "phone", e.Phone, "area", area, "err", err)
			continue
		}
		said = append(said, elderConsentAreaSummary(area, consent))
	}
	if len(said) == 0 {
		a.tellElderHelpers(ctx, d, elder.Helpers(e), fmt.Sprintf("%s не дала(л) ясный ответ ни на один вопрос — попробуй позвонить ещё раз.", e.Name))
		return
	}
	a.tellElderHelpers(ctx, d, elder.Helpers(e), fmt.Sprintf("%s ответила(л): %s.", e.Name, strings.Join(said, "; ")))
}

func elderConsentAreaSummary(area string, consent bool) string {
	yesNo := "нет"
	if consent {
		yesNo = "да"
	}
	switch area {
	case elder.AreaHelp:
		return "помогать и напоминать — " + yesNo
	case elder.AreaAlerts:
		return "сообщать о подозрительных звонках и тревоге — " + yesNo
	case elder.AreaDigest:
		return "вечерний итог дня — " + yesNo
	default:
		return area + " — " + yesNo
	}
}
