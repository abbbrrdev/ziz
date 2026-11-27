package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/places"
)

// fakeFinder is a places.Finder stub: Search always returns the same list,
// regardless of the query, so tests can focus on what runFindPlaces does
// with the result.
type fakeFinder struct {
	found  []places.Place
	source string
}

func (f *fakeFinder) Search(context.Context, string, float64, float64, int, int, time.Time) ([]places.Place, error) {
	return f.found, nil
}
func (f *fakeFinder) Source() string { return f.source }

// fakeShortLinker records every URL it was asked to shorten and returns a
// deterministic fake short link.
type fakeShortLinker struct{ shortened []string }

func (f *fakeShortLinker) Shorten(longURL string) (string, error) {
	f.shortened = append(f.shortened, longURL)
	return "https://ziz.example/l/abc", nil
}

// TestFindPlacesNeverLeaksRawCoordinates is the regression test for bug 6:
// a place with no street address (common for OpenStreetMap results) must
// not expose its raw lat/lon to the model — it gets a short map_url instead
// (via ShortLinker), built from places.MapURL. A place that does have a
// street address keeps neither lat/lon nor a map_url — there's no need.
func TestFindPlacesNeverLeaksRawCoordinates(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	finder := &fakeFinder{source: "OpenStreetMap", found: []places.Place{
		{ID: "1", Name: "Кафе без улицы", Lat: 51.1801, Lon: 71.446},
		{ID: "2", Name: "Кафе с адресом", Address: "Кунаева 10", Lat: 51.2, Lon: 71.5},
	}}
	a.SetPlaces(finder)
	linker := &fakeShortLinker{}
	a.SetShortLinker(linker)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "find_places", Input: json.RawMessage(`{"query":"кафе"}`)})
	if res.IsError {
		t.Fatalf("find_places failed: %+v", res)
	}
	if strings.Contains(res.Content, `"lat"`) || strings.Contains(res.Content, `"lon"`) {
		t.Fatalf("raw coordinates leaked to the model: %s", res.Content)
	}
	if !strings.Contains(res.Content, `"map_url":"https://ziz.example/l/abc"`) {
		t.Fatalf("addressless place must carry a short map_url: %s", res.Content)
	}
	if len(linker.shortened) != 1 || !strings.Contains(linker.shortened[0], "2gis.kz/geo/71.446,51.1801") {
		t.Fatalf("shortened the wrong (or no) URL: %v", linker.shortened)
	}
}

type waSender struct{ to, text []string }

func (w *waSender) Send(_ context.Context, to, text string) error {
	w.to, w.text = append(w.to, to), append(w.text, text)
	return nil
}

// TestBookingThroughWhatsApp is also the audit's own prescribed test shape
// for docs/security-audit-2026-11.md #9: a model call to an external-action
// tool, with perfectly valid arguments, must not itself cause anything to
// go out — nothing is sent to WhatsApp until a verified "Да" (simulated
// here by calling RunConfirmedTool directly, as internal/app's real
// confirmation resolution would after consuming the pending action) runs
// the tool for real, exactly once.
func TestBookingThroughWhatsApp(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "c1", Name: "contact_business", Input: json.RawMessage(
			`{"business":"Хинкальная, Кунаева 10","phone":"+7 701 111 22 33","purpose":"столик на 4, сегодня 19:00, на имя Рауан",
			  "message":"Здравствуйте! Пишу по поручению Рауана — можно столик на 4 человека сегодня на 19:00?"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Показал подтверждение"}}},
	}}
	a, _ := newTestAgent(t, llm)
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)

	replies, err := a.Handle(context.Background(), "tg:1", "забронируй Хинкальную на 4 сегодня в 19")
	if err != nil || replies[0] != "Показал подтверждение" {
		t.Fatalf("replies=%v err=%v", replies, err)
	}
	if len(wa.to) != 0 {
		t.Fatalf("nothing must be sent before a verified Да: whatsapp = %v %v", wa.to, wa.text)
	}
	if len(gate.calls) != 1 || gate.calls[0].kind != "contact_business" || !strings.Contains(gate.calls[0].summary, "Хинкальная") {
		t.Fatalf("Propose calls = %+v", gate.calls)
	}

	// internal/app's real resolution would call this strictly after a
	// verified Да consumed the matching pending action exactly once.
	out, err := a.RunConfirmedTool(context.Background(), "contact_business", "tg:1", "", gate.calls[0].args)
	if err != nil {
		t.Fatal(err)
	}
	if len(wa.to) != 1 || wa.to[0] != "wa:+77713061616" || !strings.Contains(wa.text[0], "+77011112233") {
		t.Fatalf("whatsapp after confirmation = %v %v", wa.to, wa.text)
	}
	sentJSON, _ := json.Marshal(out)
	var sent struct {
		ChatID string `json:"chat_id"`
	}
	if err := json.Unmarshal(sentJSON, &sent); err != nil || sent.ChatID == "" {
		t.Fatalf("RunConfirmedTool result = %s, err = %v", sentJSON, err)
	}

	th, ok := svc.Incoming("wa:77713061616@s.whatsapp.net", []string{"+77713061616"}, "Есть только на 19:30")
	if !ok {
		t.Fatal("reply not matched")
	}
	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Есть только 19:30 — берём?"}}}}
	if _, err := a.Handle(context.Background(), "tg:1", "[Заведение «Хинкальная» ответило: «Есть только на 19:30»]"); err != nil {
		t.Fatal(err)
	}
	// the open chat with its messages is part of the system prompt
	sys := sysText(llm.reqs[len(llm.reqs)-1].System)
	if !strings.Contains(sys, th.ID) || !strings.Contains(sys, "Есть только на 19:30") || !strings.Contains(sys, "business:") {
		t.Fatalf("system prompt lacks the open chat:\n%s", sys)
	}
}

// TestBusinessReplyTargetsCorrectThreadWithTwoOpen is a regression test for
// a bug where business_reply's chat_id field lacked a `json:"chat_id"` tag,
// so Go's case-insensitive-only matching never populated it from the
// model's snake_case argument. It only "worked" by accident when exactly
// one thread was open (outreach.resolve's single-open-thread fallback);
// with two, resolve("") returns an ambiguous error instead of guessing.
func TestBusinessReplyTargetsCorrectThreadWithTwoOpen(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)
	// business_reply is pending-gated (docs/security-audit-2026-11.md #9);
	// this test is about which thread it resolves to, not about the gate
	// itself (confirm_test.go), so auto-approve to still exercise the real
	// outreach.Reply call and its wa.text side effect below.
	a.SetConfirmGate(autoApproveGate{a})

	th1, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}
	th2, err := svc.Start(context.Background(), "tg:1", "Барбершоп", "+77022223344", "запись", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "business_reply",
			Input: json.RawMessage(`{"chat_id":"` + th2.ID + `","message":"Давайте на 15:00"}`)})
	if res.IsError {
		t.Fatalf("business_reply with two open threads should resolve chat_id, got %+v", res)
	}
	if last := wa.text[len(wa.text)-1]; last != "Давайте на 15:00" {
		t.Fatalf("message should have gone to the targeted thread, got %q", last)
	}
	// thread 1 must be untouched
	active := svc.Active("tg:1")
	for _, th := range active {
		if th.ID == th1.ID && len(th.Messages) != 1 {
			t.Fatalf("thread 1 should be untouched: %+v", th)
		}
	}
}

// TestCloseBusinessChatTargetsCorrectThreadWithTwoOpen is the same
// regression, for close_business_chat.
func TestCloseBusinessChatTargetsCorrectThreadWithTwoOpen(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	wa := &waSender{}
	svc, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOutreach(svc)

	th1, err := svc.Start(context.Background(), "tg:1", "Хинкальная", "+77011112233", "столик", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}
	th2, err := svc.Start(context.Background(), "tg:1", "Барбершоп", "+77022223344", "запись", "Здравствуйте")
	if err != nil {
		t.Fatal(err)
	}

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "close_business_chat",
			Input: json.RawMessage(`{"chat_id":"` + th2.ID + `","status":"confirmed","summary":"Записались на 15:00"}`)})
	if res.IsError || !strings.Contains(res.Content, th2.ID) {
		t.Fatalf("close_business_chat with two open threads should close thread 2, got %+v", res)
	}
	active := svc.Active("tg:1")
	if len(active) != 1 || active[0].ID != th1.ID {
		t.Fatalf("only thread 1 should remain open: %+v", active)
	}
}

func TestBookingToolsWithoutOutreach(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "contact_business", Input: json.RawMessage(`{"business":"x","phone":"+77011112233","purpose":"x","message":"x"}`)})
	if !res.IsError {
		t.Fatal("contact_business without outreach must fail")
	}
	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "find_places", Input: json.RawMessage(`{"query":"кафе"}`)})
	if !res.IsError || !strings.Contains(res.Content, "not configured") {
		t.Fatalf("find_places without a key = %+v", res)
	}
}
