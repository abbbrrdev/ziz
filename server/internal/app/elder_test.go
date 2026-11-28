package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/voice"
)

// testCallsConfig is just enough for newCalls to return a non-nil
// *voice.Service — these tests never actually complete a real call.
func testCallsConfig() *config.Config {
	return &config.Config{CallsDirect: true, Calls: voice.ModeTest, SIPUser: "test", SIPPassword: "secret", SIPServer: "127.0.0.1:1",
		OutreachTestTo: "+77713061616", DialFormat: "8", CallMax: time.Minute}
}

func newElderTestApp(t *testing.T) (*app, *dispatcher, *fakeSender, *elder.Store, elder.Elder) {
	t.Helper()
	a, _, _, d, sender := newTaskTestApp(t, &taskScriptedLLM{})
	a.cfg.ElderCallsMaxDay = 4
	s, err := elder.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.elders = s
	e, err := s.Add(elder.Elder{Name: "Роза апа", Phone: "+77011111111", Helpers: []elder.Helper{{Handle: "tg:1", Name: "Рауан"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea(e.Phone, elder.AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.ConsentHelp = true
	return a, d, sender, s, e
}

func TestTellElderHelpersSendsAndSavesHistory(t *testing.T) {
	a, d, sender, _, e := newElderTestApp(t)
	a.tellElderHelpers(context.Background(), d, elder.Helpers(e), "привет")
	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|привет" {
		t.Fatalf("sent = %v", got)
	}
	if facts := a.store.User("tg:1", 0).History; len(facts) != 1 || facts[0].Text != "привет" {
		t.Fatalf("helper history = %+v", facts)
	}
}

func TestOnElderReminderDoneAnsweredSendsReportWithDigestConsent(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	if err := s.SetConsentArea(e.Phone, elder.AreaDigest, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.ConsentDigest = true
	rem, err := s.AddReminder(e.Phone, "20:00", "вечерние таблетки")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	if _, _, err := s.MissedCall(e.Phone, rem.ID, now); err != nil {
		t.Fatal(err)
	}
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "done", Summary: "ответила, всё хорошо"}, now.Add(time.Minute))
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "Роза апа") || !strings.Contains(got[0], "ответила, всё хорошо") {
		t.Fatalf("report = %v", got)
	}
	n, _, err := s.MissedCall(e.Phone, rem.ID, now.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("a successful call should reset the missed streak, got %d", n)
	}
}

func TestOnElderReminderDoneAnsweredWithoutDigestConsentStaysSilent(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	rem, err := s.AddReminder(e.Phone, "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	// ConsentDigest is false by default — a routine answered-call report
	// must stay silent, unlike the safety-signal escalations below.
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "done"}, time.Now())
	time.Sleep(50 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("a routine report must respect AreaDigest=false: %v", got)
	}
}

func TestOnElderReminderDoneEscalatesAfterTwoConsecutiveMisses(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	rem, err := s.AddReminder(e.Phone, "20:00", "вечерние таблетки")
	if err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "no_answer"}, day1)
	time.Sleep(50 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("a single miss must not escalate: %v", got)
	}
	day2 := day1.AddDate(0, 0, 1)
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "no_answer"}, day2)
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "два раза подряд") {
		t.Fatalf("expected an escalation after two consecutive misses: %v", got)
	}
}

func TestOnElderReminderDonePausesAfterThreeConsecutiveMisses(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	rem, err := s.AddReminder(e.Phone, "20:00", "вечерние таблетки")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "no_answer"}, day)
	waitForSent(t, sender, 0) // first miss: silent
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "no_answer"}, day.AddDate(0, 0, 1))
	waitForSent(t, sender, 1) // second miss: escalation
	a.onElderReminderDone(context.Background(), d, e, rem, voice.Result{Status: "no_answer"}, day.AddDate(0, 0, 2))
	got := waitForSent(t, sender, 2)
	if !strings.Contains(got[1], "на паузу") {
		t.Fatalf("expected a pause notification on the third consecutive miss: %v", got)
	}
	updated, _ := s.FindByPhone(e.Phone)
	if !updated.Schedule[0].Paused {
		t.Fatal("the reminder should now be paused in the store")
	}
}

func TestReportElderIncomingCallRespectsDigestConsent(t *testing.T) {
	a, d, sender, _, e := newElderTestApp(t)
	a.reportElderIncomingCall(d, e, voice.IncomingResult{Handle: e.Phone, Known: true, Duration: time.Minute})
	time.Sleep(50 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("AreaDigest=false must suppress the call report: %v", got)
	}
	e.ConsentDigest = true
	a.reportElderIncomingCall(d, e, voice.IncomingResult{Handle: e.Phone, Known: true, Duration: time.Minute, Summary: "записал к терапевту"})
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "записал к терапевту") {
		t.Fatalf("report = %v", got)
	}
}

func TestOnElderConsentDoneRecordsAllThreeAreasIndependently(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	res := voice.Result{Status: "done", ConsentAnswers: map[string]bool{
		elder.AreaHelp: true, elder.AreaAlerts: false, elder.AreaDigest: true,
	}}
	a.onElderConsentDone(context.Background(), d, e, res)
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "помогать и напоминать — да") ||
		!strings.Contains(got[0], "подозрительных звонках и тревоге — нет") ||
		!strings.Contains(got[0], "вечерний итог дня — да") {
		t.Fatalf("notification = %v", got)
	}
	updated, ok := s.FindByPhone(e.Phone)
	if !ok || !updated.ConsentHelp || updated.ConsentAlerts || !updated.ConsentDigest {
		t.Fatalf("stored consents = %+v", updated)
	}
}

func TestOnElderConsentDoneNoAnswerLeavesConsentsUntouched(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	a.onElderConsentDone(context.Background(), d, e, voice.Result{Status: "no_answer"})
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "Не получилось") {
		t.Fatalf("notification = %v", got)
	}
	updated, ok := s.FindByPhone(e.Phone)
	if !ok || !updated.ConsentHelp || updated.ConsentAlerts || updated.ConsentDigest {
		t.Fatalf("consents must stay exactly as before a no_answer: %+v", updated)
	}
}

func TestElderConsentCallerErrorsWhenCallsDisabled(t *testing.T) {
	a, d, _, _, e := newElderTestApp(t)
	a.calls = nil
	if err := a.elderConsentCaller(d)(context.Background(), e); err == nil {
		t.Fatal("expected an error when telephony is off")
	}
}

func TestElderConsentCallerErrorsDuringQuietHours(t *testing.T) {
	a, _, _, _, e := newElderTestApp(t)
	a.calls = newCalls(testCallsConfig(), a.log)
	a.clock = func() time.Time { return time.Date(2026, 1, 1, 23, 0, 0, 0, a.cfg.Location) }
	if err := a.elderConsentCaller(nil)(context.Background(), e); err == nil || !strings.Contains(err.Error(), "quiet hours") {
		t.Fatalf("expected a quiet-hours error, got %v", err)
	}
}

func TestAllowElderCallRespectsDailyLimit(t *testing.T) {
	a, _, _, _, e := newElderTestApp(t)
	a.cfg.ElderCallsMaxDay = 2
	if !a.allowElderCall(e.Phone) {
		t.Fatal("first call of the day should be allowed")
	}
	a.markElderCallSent(e.Phone)
	if !a.allowElderCall(e.Phone) {
		t.Fatal("second call of the day should be allowed")
	}
	a.markElderCallSent(e.Phone)
	if a.allowElderCall(e.Phone) {
		t.Fatal("a third call the same day must be refused")
	}
}

func TestTickElderRemindersSkipsWhenDailyLimitReached(t *testing.T) {
	a, d, _, s, e := newElderTestApp(t)
	a.cfg.ElderCallsMaxDay = 1
	a.calls = newCalls(testCallsConfig(), a.log)
	if _, err := s.AddReminder(e.Phone, "20:00", "таблетки"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	a.clock = func() time.Time { return now }
	a.markElderCallSent(e.Phone) // the day's one allowed call already used up
	// tickElderReminders must skip the due reminder instead of placing a
	// second call — exercised indirectly: no panic, and the reminder is
	// still due (never marked called or missed) because it was skipped.
	a.tickElderReminders(context.Background(), d)
	time.Sleep(50 * time.Millisecond)
	if due := s.Due(now); len(due) != 1 {
		t.Fatalf("a skipped reminder must remain due, not consumed: %+v", due)
	}
}

func TestTickElderDailySummaryReportsAnsweredAndMissed(t *testing.T) {
	a, d, sender, s, e := newElderTestApp(t)
	if err := s.SetConsentArea(e.Phone, elder.AreaDigest, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	rem, err := s.AddReminder(e.Phone, "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)
	if err := s.MarkReminderCalled(e.Phone, rem.ID, now); err != nil {
		t.Fatal(err)
	}
	a.tickElderDailySummary(context.Background(), d, now)
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "Итог дня") || !strings.Contains(got[0], "✅") {
		t.Fatalf("daily summary = %v", got)
	}
}
