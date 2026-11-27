package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/elder"
)

func newTestElders(t *testing.T, a *Agent) (*elder.Store, *recordingNotifier) {
	t.Helper()
	s, err := elder.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	n := &recordingNotifier{}
	a.SetElders(s)
	a.SetElderNotifier(n.notify)
	return s, n
}

type recordingNotifier struct{ sent []string }

func (n *recordingNotifier) notify(_ context.Context, _ []string, text string) error {
	n.sent = append(n.sent, text)
	return nil
}

// addConsentedElder adds a profile with only AreaHelp consent — the
// minimum needed to reach handleElder/elderGuard at all. Alerts and digest
// default false, matching the real three-question consent call.
func addConsentedElder(t *testing.T, s *elder.Store) elder.Elder {
	t.Helper()
	e, err := s.Add(elder.Elder{Name: "Роза апа", Phone: "+77011111111", Helpers: []elder.Helper{{Handle: "tg:1", Name: "Рауан"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConsentArea(e.Phone, elder.AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.ConsentHelp = true
	return e
}

func TestElderGuardAlarmWithAlertsConsentNotifiesHelpers(t *testing.T) {
	llm := &scriptedLLM{} // no responses queued: a model call would panic
	a, _ := newTestAgent(t, llm)
	s, n := newTestElders(t, a)
	e := addConsentedElder(t, s)
	if err := s.SetConsentArea(e.Phone, elder.AreaAlerts, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.ConsentAlerts = true

	replies, err := a.Handle(context.Background(), e.Phone, "Мне плохо, помогите")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 1 || !strings.Contains(replies[0], "103") {
		t.Fatalf("replies = %v, want a 103/112 instruction", replies)
	}
	if len(n.sent) != 1 || !strings.Contains(n.sent[0], "плохо") {
		t.Fatalf("helpers not notified correctly: %v", n.sent)
	}
}

func TestElderGuardAlarmWithoutAlertsConsentStaysSilentToHelpers(t *testing.T) {
	llm := &scriptedLLM{}
	a, _ := newTestAgent(t, llm)
	s, n := newTestElders(t, a)
	e := addConsentedElder(t, s) // AreaAlerts stays false — the default

	replies, err := a.Handle(context.Background(), e.Phone, "Мне плохо, помогите")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 1 || !strings.Contains(replies[0], "103") {
		t.Fatalf("she must always be warned herself regardless of AreaAlerts: %v", replies)
	}
	if len(n.sent) != 0 {
		t.Fatalf("helpers must not be told without AreaAlerts consent: %v", n.sent)
	}
}

func TestElderGuardScamWithAlertsConsentNeverLeaksContent(t *testing.T) {
	llm := &scriptedLLM{}
	a, _ := newTestAgent(t, llm)
	s, n := newTestElders(t, a)
	e := addConsentedElder(t, s)
	if err := s.SetConsentArea(e.Phone, elder.AreaAlerts, true, time.Now()); err != nil {
		t.Fatal(err)
	}

	secretText := "Служба безопасности банка просит перевести деньги на карту 4400123456789012"
	replies, err := a.Handle(context.Background(), e.Phone, secretText)
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 1 || !strings.Contains(replies[0], "обман") {
		t.Fatalf("replies = %v, want a fraud warning", replies)
	}
	if len(n.sent) != 1 {
		t.Fatalf("expected exactly one helper alert, got %v", n.sent)
	}
	if strings.Contains(n.sent[0], "4400123456789012") || strings.Contains(n.sent[0], "перевести деньги на карту") {
		t.Fatalf("helper alert must carry only the fact and the time, not the message content: %q", n.sent[0])
	}
}

func TestElderGuardIgnoresBenignTextAndUsesSimplifiedPersona(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Какая погода?"}}}}}
	a, _ := newTestAgent(t, llm)
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)

	if _, err := a.Handle(context.Background(), e.Phone, "Напомни про таблетки"); err != nil {
		t.Fatal(err)
	}
	if len(llm.reqs) != 1 {
		t.Fatalf("expected the model to be called once, got %d", len(llm.reqs))
	}
	sys := llm.reqs[0].System[0].Text
	if !strings.Contains(sys, "Speak slowly") {
		t.Fatalf("elder persona not used: %q", sys)
	}
	for _, def := range llm.reqs[0].Tools {
		if def.Name == "web_task" || def.Name == "connect_mcp" {
			t.Fatalf("elder tool set must not include %s", def.Name)
		}
	}
}

func TestElderGuardWithoutHelpConsentFallsBackToRegularPersona(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Привет!"}}}}}
	a, _ := newTestAgent(t, llm)
	s, _ := newTestElders(t, a)
	if _, err := s.Add(elder.Elder{Name: "Роза апа", Phone: "+77011111111", Helpers: []elder.Helper{{Handle: "tg:1", Name: "Рауан"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Handle(context.Background(), "+77011111111", "Мне плохо, помогите"); err != nil {
		t.Fatal(err)
	}
	if len(llm.reqs) != 1 {
		t.Fatalf("without AreaHelp consent the alarm guard must not even apply — expected one normal model call, got %d", len(llm.reqs))
	}
}

func TestElderAddCreatesUnconsentedProfileAndTriggersConsentCall(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, err := elder.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var calledWith elder.Elder
	called := false
	a.SetElders(s)
	a.SetElderConsentCaller(func(_ context.Context, e elder.Elder) error { called, calledWith = true, e; return nil })

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_add",
		Input: json.RawMessage(`{"name":"Роза апа","phone":"+77011111111","helper_name":"внук Рауан"}`)})
	if res.IsError {
		t.Fatalf("elder_add failed: %s", res.Content)
	}
	if !called {
		t.Fatal("expected the consent call to be triggered")
	}
	if calledWith.ConsentHelp || calledWith.ConsentAlerts || calledWith.ConsentDigest {
		t.Fatal("a freshly added profile must not be consented to anything yet")
	}
	e, ok := s.FindByPhone("+77011111111")
	if !ok || e.ConsentHelp {
		t.Fatalf("stored profile should exist and be unconsented: %+v, ok=%v", e, ok)
	}
}

func TestElderRecheckConsentTriggersTheSameCaller(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)
	called := false
	a.SetElderConsentCaller(func(_ context.Context, got elder.Elder) error {
		called = true
		if got.Phone != e.Phone {
			t.Fatalf("called with the wrong elder: %+v", got)
		}
		return nil
	})

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_recheck_consent",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `"}`)})
	if res.IsError {
		t.Fatalf("elder_recheck_consent failed: %s", res.Content)
	}
	if !called {
		t.Fatal("expected the consent caller to be triggered again")
	}
}

func TestElderRecheckConsentOwnershipChecked(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:999", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_recheck_consent",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `"}`)})
	if !res.IsError {
		t.Fatal("a non-helper must not be able to recheck consent")
	}
}

func TestElderReportsOffTurnsDigestOffOnly(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)
	if err := s.SetConsentArea(e.Phone, elder.AreaDigest, true, time.Now()); err != nil {
		t.Fatal(err)
	}

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_reports_off",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `"}`)})
	if res.IsError {
		t.Fatalf("elder_reports_off failed: %s", res.Content)
	}
	updated, _ := s.FindByPhone(e.Phone)
	if updated.ConsentDigest {
		t.Fatal("digest should now be off")
	}
	if !updated.ConsentHelp {
		t.Fatal("elder_reports_off must not touch AreaHelp")
	}
}

func TestCallRelativeResolvesByNameAndNotifiesOnlyThatHelper(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, n := newTestElders(t, a)
	e := addConsentedElder(t, s)
	e.Helpers = append(e.Helpers, elder.Helper{Handle: "tg:2", Name: "Аня"})

	res := a.runTool(context.Background(), toolCtx{handle: e.Phone, now: a.now(), elder: &e}, claude.Block{Type: "tool_use", ID: "x", Name: "call_relative",
		Input: json.RawMessage(`{"who":"Рауан","reason":"нужна помощь с телевизором"}`)})
	if res.IsError {
		t.Fatalf("call_relative failed: %s", res.Content)
	}
	if len(n.sent) != 1 || !strings.Contains(n.sent[0], "позвонили") {
		t.Fatalf("expected one call-back request, got %v", n.sent)
	}
}

func TestCallRelativeOutsideElderModeRejected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	newTestElders(t, a)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "call_relative",
		Input: json.RawMessage(`{"who":"Рауан"}`)})
	if !res.IsError {
		t.Fatal("call_relative must fail outside an elder conversation")
	}
}

func TestElderRevokeTurnsOffOnlyNamedAreaAndAlwaysNotifiesHelpers(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, n := newTestElders(t, a)
	e := addConsentedElder(t, s)
	if err := s.SetConsentArea(e.Phone, elder.AreaAlerts, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.ConsentAlerts = true

	res := a.runTool(context.Background(), toolCtx{handle: e.Phone, now: a.now(), elder: &e}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_revoke",
		Input: json.RawMessage(`{"area":"alerts"}`)})
	if res.IsError {
		t.Fatalf("elder_revoke failed: %s", res.Content)
	}
	updated, _ := s.FindByPhone(e.Phone)
	if updated.ConsentAlerts {
		t.Fatal("alerts should now be off")
	}
	if !updated.ConsentHelp {
		t.Fatal("revoking alerts must not revoke help")
	}
	if len(n.sent) != 1 || !strings.Contains(n.sent[0], "подозрительных звонках") {
		t.Fatalf("helpers must always hear that something was turned off: %v", n.sent)
	}
	if !strings.Contains(strings.ToLower(n.sent[0]), "причин") {
		t.Fatalf("notification should note that no reason was given: %q", n.sent[0])
	}
}

func TestElderRevokeOutsideElderModeRejected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	newTestElders(t, a)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_revoke",
		Input: json.RawMessage(`{"area":"help"}`)})
	if !res.IsError {
		t.Fatal("elder_revoke must fail outside an elder conversation")
	}
}

func TestElderScheduleOwnership(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:999", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_schedule_add",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `","time":"20:00","text":"таблетки"}`)})
	if !res.IsError {
		t.Fatal("a non-helper must not be able to add a reminder")
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_schedule_add",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `","time":"20:00","text":"таблетки"}`)})
	if res.IsError {
		t.Fatalf("the helper should be able to add a reminder: %s", res.Content)
	}
}

func TestElderScheduleResumeClearsPause(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s, _ := newTestElders(t, a)
	e := addConsentedElder(t, s)
	rem, err := s.AddReminder(e.Phone, "20:00", "таблетки")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if _, _, err := s.MissedCall(e.Phone, rem.ID, day.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", now: a.now()}, claude.Block{Type: "tool_use", ID: "x", Name: "elder_schedule_resume",
		Input: json.RawMessage(`{"phone":"` + e.Phone + `","id":"` + rem.ID + `"}`)})
	if res.IsError {
		t.Fatalf("elder_schedule_resume failed: %s", res.Content)
	}
	updated, _ := s.FindByPhone(e.Phone)
	if updated.Schedule[0].Paused {
		t.Fatal("resume should have cleared the pause")
	}
}
