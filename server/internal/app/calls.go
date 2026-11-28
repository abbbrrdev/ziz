package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/voice"
)

// newCalls builds the phone-call service from config, or nil when calls are off.
func newCalls(cfg *config.Config, log *slog.Logger) *voice.Service {
	if cfg.Calls == voice.ModeOff || cfg.SIPUser == "" {
		return nil
	}
	mode := cfg.Calls
	if cfg.Outreach == voice.ModeTest {
		mode = voice.ModeTest
	}
	return voice.New(voice.Config{
		Mode: mode, Direct: cfg.CallsDirect, TestTo: cfg.OutreachTestTo, DialFormat: cfg.DialFormat,
		Account:   voice.Account{Server: cfg.SIPServer, User: cfg.SIPUser, Password: cfg.SIPPassword, STUN: cfg.STUN},
		OpenAIKey: cfg.OpenAIKey, Model: cfg.VoiceModel, Voice: cfg.Voice, MaxConcurrency: 2,
		MaxCallTime: cfg.CallMax, HoldMax: cfg.HoldMax, HoldAllow: cfg.HoldAllow,
		ZadarmaKey: cfg.ZadarmaKey, ZadarmaSecret: cfg.ZadarmaSecret,
	}, log)
}

// allowCall reports the quota for existing callers; reserveCall atomically
// counts a phone attempt before it can be sent.
func (a *app) allowCall(handle string) bool {
	return a.store.AllowCallToday(handle, a.now().In(a.cfg.Location).Format(time.DateOnly), a.cfg.CallsUserMaxDay)
}

// reserveCall counts an attempt before dialing, atomically and fail-closed.
func (a *app) reserveCall(handle string) bool {
	ok, err := a.store.ReserveCallToday(handle, a.now().In(a.cfg.Location).Format(time.DateOnly), a.cfg.CallsUserMaxDay)
	if err != nil {
		a.log.Warn("call: could not reserve quota", "err", err)
		return false
	}
	return ok
}

func (a *app) recordCallUsage(req voice.Request, res voice.Result) {
	if res.Duration <= 0 {
		return
	}
	ctx := usage.With(context.Background(), req.Owner, usage.FeatureCalls)
	minutes := res.Duration.Minutes()
	a.recordUsage(ctx, usage.Event{Provider: "zadarma", Model: "outbound", Requests: 1, CallMinutes: minutes})
	// Realtime exposes no final token usage on this legacy session path; keep
	// the measured audio duration so an unknown-price warning is explicit
	// instead of inventing a token estimate.
	a.recordUsage(ctx, usage.Event{Provider: "openai", Model: a.cfg.VoiceModel, Requests: 1, AudioSeconds: res.Duration.Seconds()})
}

// onIncomingCall reacts to Service.Listen once a call to Ziz's own number is
// over: a stranger just gets logged (there's no chat to tell), a known
// caller gets a short note in their own conversation — whatever they asked
// for over the phone went through Service.Assistant (agent.Handle) already
// and is already in their history; this is just "that just happened".
func (a *app) onIncomingCall(d *dispatcher, r voice.IncomingResult) {
	if a.elders != nil {
		if e, ok := a.elders.FindByPhone(r.Handle); ok {
			a.reportElderIncomingCall(d, e, r) // she has no chat of her own — her helpers get the report
			return
		}
	}
	if !r.Known {
		a.log.Info("incoming call: unknown number", "duration", r.Duration)
		return
	}
	if r.Duration > 0 {
		ctx := usage.With(context.Background(), r.Handle, usage.FeatureCalls)
		a.recordUsage(ctx, usage.Event{Provider: "zadarma", Model: "inbound", Requests: 1, CallMinutes: r.Duration.Minutes()})
		a.recordUsage(ctx, usage.Event{Provider: "openai", Model: a.cfg.VoiceModel, Requests: 1, AudioSeconds: r.Duration.Seconds()})
	}
	d.dispatchSystem(r.Handle, r.Handle, incomingCallNote(r))
}

func incomingCallNote(r voice.IncomingResult) string {
	return fmt.Sprintf("[Только что завершился твой звонок по телефону на номер Ziz (%s). Если во время разговора через ask_ziz что-то "+
		"обсуждали — это уже в истории выше, повторять не нужно. Если есть что добавить — скажи коротко, иначе можно ничего не отвечать.]",
		r.Duration)
}

// defaultCallEventDuration is used for bookings confirmed by phone, which
// don't get an explicit duration the way calendar_add_event's "end" would.
const defaultCallEventDuration = 90 * time.Minute

// scheduleCallEvent puts a phone-confirmed booking on the calendar, same as
// close_business_chat does for WhatsApp bookings (see agent/business.go).
func (a *app) scheduleCallEvent(ctx context.Context, req voice.Request, res voice.Result) {
	if a.calendar == nil {
		return
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", res.StartsAt, a.cfg.Location)
	if err != nil {
		a.log.Warn("calendar: parse call starts_at", "handle", req.Owner, "err", err)
		return
	}
	notes := res.Summary
	if res.People > 0 {
		notes = fmt.Sprintf("%s (на %d человек)", notes, res.People)
	}
	if _, err := a.agent.ScheduleEvent(ctx, req.Owner, req.Business, res.Address, start, start.Add(defaultCallEventDuration), notes); err != nil {
		a.log.Warn("calendar: auto add from call", "handle", req.Owner, "err", err)
	}
}

// callNote tells the person's conversation how a call went.
func callNote(req voice.Request, res voice.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Звонок в «%s» завершён", req.Business)
	if res.Duration > 0 {
		fmt.Fprintf(&b, " (%s)", res.Duration)
	}
	fmt.Fprintf(&b, ". Итог: %s — %s", res.Status, res.Summary)
	if len(res.Transcript) > 0 {
		b.WriteString("\nРасшифровка:")
		for _, l := range res.Transcript {
			who := "заведение"
			if l.Who == "ziz" {
				who = "ты"
			}
			fmt.Fprintf(&b, "\n%s: %s", who, l.Text)
		}
	}
	b.WriteString("\nЭто итог звонка, не моё сообщение. Сообщи мне коротко результат: confirmed — все детали и предложи напомнить; " +
		"needs_decision — что предложили и спроси, как ответить; declined — предложи другое место; no_answer/failed — предложи WhatsApp или другое место.]")
	return b.String()
}

// callOnce is `ziz call <+7…> <what to achieve>`: a direct test call from the terminal.
func callOnce(ctx context.Context, phone, purpose string) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	svc := newCalls(cfg, newLogger())
	if svc == nil {
		return errors.New("звонки выключены: нужны ZIZ_SIP_USER, ZIZ_SIP_PASSWORD и ZIZ_CALLS≠off")
	}
	svc.Record = true // keep what the other side said: we transcribe it below
	if err := svc.Enabled(); err != nil {
		return err
	}
	done := make(chan voice.Result, 1)
	target, err := svc.Start(ctx, voice.Request{Owner: "cli", Business: "тестовый звонок", Phone: phone, Purpose: purpose, OnBehalf: "Рауана"},
		func(_ voice.Request, r voice.Result) { done <- r })
	if err != nil {
		return err
	}
	fmt.Printf("📞 звоню на %s…\n", target)
	res := <-done
	for _, l := range res.Transcript {
		fmt.Printf("  %s: %s\n", l.Who, l.Text)
	}
	fmt.Printf("итог: %s — %s (%s)\n", res.Status, res.Summary, res.Duration)
	if len(res.Recording) > 0 {
		path := filepath.Join(cfg.DataDir, "last-call.wav")
		if err := os.WriteFile(path, res.Recording, 0o600); err == nil {
			fmt.Println("запись собеседника:", path)
		}
		if cfg.OpenAIKey != "" {
			tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			text, err := speech.New(cfg.OpenAIKey, cfg.STTModel).Transcribe(tctx, res.Recording, "audio/wav")
			cancel()
			if err != nil {
				fmt.Println("расшифровать запись не вышло:", err)
			} else {
				fmt.Printf("что было слышно на линии: «%s»\n", strings.TrimSpace(text))
			}
		}
	}
	return nil
}
