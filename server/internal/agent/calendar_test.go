package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/outreach"
)

func newTestCalendar(t *testing.T, loc *time.Location) *calendar.Service {
	t.Helper()
	svc, err := calendar.NewService(t.TempDir(), testKey, loc, nil, func(path string) string { return "https://ziz.example.kz" + path })
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestCalendarToolsWithoutCalendarConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"connect_calendar", "calendar_list", "calendar_free_slots", "calendar_add_event", "calendar_update_event", "calendar_delete_event"} {
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name,
				Input: json.RawMessage(`{"date":"2026-11-13","start":"2026-11-13 19:00","id":"x"}`)})
		if !res.IsError || !strings.Contains(res.Content, "not configured") {
			t.Fatalf("%s without calendar configured = %+v", name, res)
		}
	}
}

func TestConnectCalendarReturnsICSLink(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCalendar(newTestCalendar(t, a.loc))
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_calendar", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "ics_url") {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "google_connect_url") {
		t.Fatal("no Google configured — must not offer a google_connect_url")
	}
}

// TestConnectCalendarAlreadyConnectedSkipsNewLink is the regression test for
// the "подключи гугл" bug: once the calendar is already on Google, calling
// connect_calendar again must not hand out a fresh google_connect_url (or
// the ics_url fallback) — just say it's already connected, same shape as
// connect_email's existing already_connected check (internal/agent/mail.go).
func TestConnectCalendarAlreadyConnectedSkipsNewLink(t *testing.T) {
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeCalendarEvents,
		})
	}))
	defer oauth.Close()
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"},
		testSecretKey(), func(path string) string { return "https://ziz.example.kz" + path })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL

	loc, _ := time.LoadLocation("Asia/Almaty")
	cal, err := calendar.NewService(t.TempDir(), testKey, loc, gsvc, func(path string) string { return "https://ziz.example.kz" + path })
	if err != nil {
		t.Fatal(err)
	}
	raw, err := cal.ConnectGoogle("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if _, _, err := testAgentGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCalendar(cal)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_calendar", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "already_connected") {
		t.Fatalf("already-connected calendar: %+v", res)
	}
	if strings.Contains(res.Content, "google_connect_url") || strings.Contains(res.Content, "ics_url") {
		t.Fatalf("already-connected calendar must not hand out a fresh link: %+v", res)
	}
}

// TestPersonaDoesNotBundleCalendarIntoGenericGoogleConnect is the persona
// half of the same regression: "подключи гугл" alone must read as email
// only, with connect_calendar (and its ics_url) reserved for when the
// person actually asked about the calendar — otherwise the model bundles a
// second bare link (the .ics subscription) into the same message as the
// connect_url, and iMessage/WhatsApp show neither as a preview card.
func TestPersonaDoesNotBundleCalendarIntoGenericGoogleConnect(t *testing.T) {
	if !strings.Contains(moduleTexts["google"], "call only connect_email, not connect_calendar") {
		t.Fatal("the google module must tell the model a generic Google-connect request means email only")
	}
	if !strings.Contains(moduleTexts["platonus"], `not in reply to a generic "connect google"`) {
		t.Fatal("the platonus module must say connect_calendar is for an explicit calendar request, not a generic Google-connect one")
	}
}

func TestCalendarAddListAndFreeSlots(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCalendar(newTestCalendar(t, a.loc))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	res := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "calendar_add_event",
		Input: json.RawMessage(`{"title":"Стрижка","start":"2026-11-13 10:00","location":"Кунаева 10"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}

	listRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "calendar_list",
		Input: json.RawMessage(`{"from":"2026-11-13","to":"2026-11-13"}`)})
	if listRes.IsError || !strings.Contains(listRes.Content, "Стрижка") {
		t.Fatalf("%+v", listRes)
	}

	slotsRes := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "z", Name: "calendar_free_slots",
		Input: json.RawMessage(`{"date":"2026-11-13"}`)})
	if slotsRes.IsError {
		t.Fatalf("%+v", slotsRes)
	}
	if !strings.Contains(slotsRes.Content, "11:00") {
		t.Fatalf("expected a free slot resuming after the booking at 11:00: %s", slotsRes.Content)
	}

	// a reminder "time to leave" should have been scheduled since the event had a location
	reminders := a.store.PendingReminders("tg:1")
	if len(reminders) != 1 || !strings.Contains(reminders[0].Text, "Кунаева 10") {
		t.Fatalf("leave reminder = %+v", reminders)
	}
	wantAt := time.Date(2026, 11, 13, 9, 30, 0, 0, a.loc)
	if !reminders[0].At.Equal(wantAt) {
		t.Fatalf("reminder at %v, want %v", reminders[0].At, wantAt)
	}
}

func TestCalendarAddEventConflictRequiresForce(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCalendar(newTestCalendar(t, a.loc))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	first := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "calendar_add_event",
		Input: json.RawMessage(`{"title":"А","start":"2026-11-13 19:00","end":"2026-11-13 20:00"}`)})
	if first.IsError {
		t.Fatalf("%+v", first)
	}

	conflict := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "calendar_add_event",
		Input: json.RawMessage(`{"title":"Б","start":"2026-11-13 19:30","end":"2026-11-13 20:30"}`)})
	if conflict.IsError || !strings.Contains(conflict.Content, "conflict") {
		t.Fatalf("overlapping event should report a conflict, not create: %+v", conflict)
	}
	list := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "z", Name: "calendar_list",
		Input: json.RawMessage(`{"from":"2026-11-13","to":"2026-11-13"}`)})
	if strings.Contains(list.Content, `"Б"`) {
		t.Fatalf("conflicting event must not have been created: %s", list.Content)
	}

	forced := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "w", Name: "calendar_add_event",
		Input: json.RawMessage(`{"title":"Б","start":"2026-11-13 19:30","end":"2026-11-13 20:30","force":true}`)})
	if forced.IsError {
		t.Fatalf("force=true should create despite the conflict: %+v", forced)
	}
}

func TestCalendarUpdateAndDeleteEvent(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetCalendar(newTestCalendar(t, a.loc))
	tc := toolCtx{handle: "tg:1", city: 1, now: a.now()}

	added := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "x", Name: "calendar_add_event",
		Input: json.RawMessage(`{"title":"А","start":"2026-11-13 19:00"}`)})
	var out struct {
		Created struct{ ID string }
	}
	json.Unmarshal([]byte(added.Content), &out)
	if out.Created.ID == "" {
		t.Fatalf("no id in %s", added.Content)
	}

	updated := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "y", Name: "calendar_update_event",
		Input: json.RawMessage(`{"id":"` + out.Created.ID + `","title":"А (перенесена)"}`)})
	if updated.IsError || !strings.Contains(updated.Content, "перенесена") {
		t.Fatalf("%+v", updated)
	}

	// calendar_delete_event is pending-gated (docs/security-audit-2026-11.md
	// #9) — a fresh fakeConfirmGate proves the card names the right event
	// (confirmSummary's own provider.Get lookup), then RunConfirmedTool
	// simulates the verified Да that actually deletes it.
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)
	shown := a.runTool(context.Background(), tc, claude.Block{Type: "tool_use", ID: "z", Name: "calendar_delete_event",
		Input: json.RawMessage(`{"id":"` + out.Created.ID + `"}`)})
	if shown.IsError || len(gate.calls) != 1 || !strings.Contains(gate.calls[0].summary, "перенесена") {
		t.Fatalf("shown=%+v calls=%+v", shown, gate.calls)
	}
	provider, _ := a.calendar.Provider("tg:1")
	if events, err := provider.List(context.Background(), time.Date(2026, 11, 13, 0, 0, 0, 0, a.loc), time.Date(2026, 11, 14, 0, 0, 0, 0, a.loc)); err != nil || len(events) != 1 {
		t.Fatalf("event must still exist before confirmation: events=%+v err=%v", events, err)
	}

	if _, err := a.RunConfirmedTool(context.Background(), "calendar_delete_event", "tg:1", "", gate.calls[0].args); err != nil {
		t.Fatal(err)
	}
	if events, err := provider.List(context.Background(), time.Date(2026, 11, 13, 0, 0, 0, 0, a.loc), time.Date(2026, 11, 14, 0, 0, 0, 0, a.loc)); err != nil || len(events) != 0 {
		t.Fatalf("event should be deleted after confirmation: events=%+v err=%v", events, err)
	}
}

func TestCloseBusinessChatSchedulesCalendarEvent(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c1", Name: "contact_business", Input: json.RawMessage(
			`{"business":"Хинкальная, Кунаева 10","phone":"+77011112233","purpose":"столик","message":"Здравствуйте"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Написал"}}},
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c2", Name: "close_business_chat", Input: json.RawMessage(
			`{"chat_id":"PLACEHOLDER","status":"confirmed","summary":"Столик на 4","starts_at":"2026-11-13 19:00","address":"Кунаева 10","people":4}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Готово!"}}},
	}}
	a, _ := newTestAgent(t, llm)
	a.SetCalendar(newTestCalendar(t, a.loc))
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	// contact_business is pending-gated (docs/security-audit-2026-11.md
	// #9); this test is about close_business_chat's own calendar side
	// effect, not the gate, so auto-approve the setup call.
	a.SetConfirmGate(autoApproveGate{a})

	if _, err := a.Handle(context.Background(), "tg:1", "забронируй Хинкальную"); err != nil {
		t.Fatal(err)
	}
	threads := svc.Active("tg:1")
	if len(threads) != 1 {
		t.Fatalf("threads = %+v", threads)
	}
	// patch the scripted close_business_chat call with the real chat id, then replay
	llm.resps = []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c2", Name: "close_business_chat", Input: json.RawMessage(
			`{"chat_id":"` + threads[0].ID + `","status":"confirmed","summary":"Столик на 4","starts_at":"2026-11-13 19:00","address":"Кунаева 10","people":4}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Готово!"}}},
	}
	replies, err := a.Handle(context.Background(), "tg:1", "подтвердили")
	if err != nil || replies[0] != "Готово!" {
		t.Fatalf("replies=%v err=%v", replies, err)
	}

	toolResult := llm.reqs[len(llm.reqs)-1].Messages[len(llm.reqs[len(llm.reqs)-1].Messages)-1].Content[0]
	if toolResult.IsError || !strings.Contains(toolResult.Content, "calendar_added") {
		t.Fatalf("expected calendar_added in the tool result, got %+v", toolResult)
	}

	provider, _ := a.calendar.Provider("tg:1")
	events, err := provider.List(context.Background(), time.Date(2026, 11, 13, 0, 0, 0, 0, a.loc), time.Date(2026, 11, 14, 0, 0, 0, 0, a.loc))
	if err != nil || len(events) != 1 || events[0].Title != "Хинкальная, Кунаева 10" || events[0].Location != "Кунаева 10" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if !strings.Contains(events[0].Notes, "на 4 человек") {
		t.Fatalf("notes should mention party size: %q", events[0].Notes)
	}

	reminders := a.store.PendingReminders("tg:1")
	if len(reminders) != 1 {
		t.Fatalf("expected a leave reminder, got %+v", reminders)
	}
}

func TestCloseBusinessChatWithoutCalendarStillCloses(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	th, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "close_business_chat", Input: json.RawMessage(
			`{"chat_id":"` + th.ID + `","status":"confirmed","summary":"Столик","starts_at":"2026-11-13 19:00"}`)})
	if res.IsError || !strings.Contains(res.Content, "confirmed") {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "calendar_added") {
		t.Fatal("no calendar configured — must not claim calendar_added")
	}
}
