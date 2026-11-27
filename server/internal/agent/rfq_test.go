package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/rfq"
)

type fakeRFQActions struct {
	called bool
	last   rfq.RFQ
}

func (f *fakeRFQActions) RequestQuotes(_ context.Context, owner string, brief rfq.Brief, venues []rfq.Venue) (rfq.RFQ, error) {
	f.called = true
	f.last = rfq.RFQ{ID: "q1", Owner: owner, Brief: brief, Venues: venues, TaskID: "t1", Deadline: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)}
	return f.last, nil
}
func (f *fakeRFQActions) Status(_, _ string) (rfq.RFQ, error) { return f.last, nil }
func (f *fakeRFQActions) Choose(context.Context, string, string, string) (rfq.RFQ, error) {
	return f.last, nil
}
func (f *fakeRFQActions) Cancel(context.Context, string, string) (rfq.RFQ, error) { return f.last, nil }

// TestRequestQuotesNeedsConfirmation covers docs/security-audit-2026-11.md
// #9: request_quotes is pending-gated, so calling it through the normal
// dispatch (a.invoke, same path a.runTool/Agent.Handle use) must not write
// to any venue by itself — only RunConfirmedTool, standing in for
// internal/app's resolution of a verified Да, does.
func TestRequestQuotesNeedsConfirmation(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeRFQActions{}
	a.SetRFQActions(f)
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)
	in := json.RawMessage(`{"brief":{"date":"2026-11-14","time":"19:00","people":15},"venues":[{"name":"Первый"},{"name":"Второй"}]}`)

	_, err := a.invoke(context.Background(), toolCtx{handle: "tg:1"}, "request_quotes", a.toolIndex["request_quotes"], in)
	if err != nil || f.called || len(gate.calls) != 1 {
		t.Fatalf("unconfirmed request err=%v called=%v calls=%+v", err, f.called, gate.calls)
	}
	if !strings.Contains(gate.calls[0].summary, "Первый") || !strings.Contains(gate.calls[0].summary, "Второй") {
		t.Fatalf("summary must name the venues: %q", gate.calls[0].summary)
	}

	if _, err := a.RunConfirmedTool(context.Background(), "request_quotes", "tg:1", "", gate.calls[0].args); err != nil || !f.called || f.last.Owner != "tg:1" {
		t.Fatalf("confirmed request err=%v called=%v last=%+v", err, f.called, f.last)
	}
}

func TestExtractQuoteUsesStructuredTool(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: "extract_quote", Input: json.RawMessage(`{"available":"yes","price_per_person":12000,"deposit":50000,"conditions":["свой алкоголь"],"status":"replied"}`)}}}}}
	a, _ := newTestAgent(t, llm)
	a.now = func() time.Time { return time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC) }
	q, err := a.ExtractQuote(context.Background(), rfq.Brief{Date: "2026-11-14", Time: "19:00", People: 15}, rfq.Venue{Name: "Кафе"}, "whatsapp", "Есть, меню 12 тыс")
	if err != nil || q.Venue != "Кафе" || q.PricePerPerson != 12000 || q.Deposit != 50000 || q.Raw != "Есть, меню 12 тыс" {
		t.Fatalf("quote=%+v err=%v", q, err)
	}
	if len(llm.reqs) != 1 || llm.reqs[0].Tools[0].Name != "extract_quote" {
		t.Fatalf("request does not require structured output: %+v", llm.reqs)
	}
}

// Задача 50 stage 2 reuses request_quotes/ExtractQuote as-is for board-game
// venues with a separate/VIP room; this is the "venue proposes a different
// time" scenario CLAUDE.md requires a test for — a counter-offer must land
// in followup/conditions, not silently become a new agreed time or deposit.
func TestExtractQuoteCapturesVenueCounterOfferForBoardgameVenue(t *testing.T) {
	raw := `{"available":"yes","deposit":10000,"conditions":["отдельная комната есть","своих игр нет, но можно принести свои"],"followup":"готовы принять не в 19:00, а в 20:00","status":"replied"}`
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: "extract_quote", Input: json.RawMessage(raw)}}}}}
	a, _ := newTestAgent(t, llm)
	a.now = func() time.Time { return time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC) }
	q, err := a.ExtractQuote(context.Background(), rfq.Brief{Date: "2026-11-27", Time: "19:00", People: 8, Wishes: "нужна отдельная или VIP комната, можно со своими играми, уточните депозит и до какого часа можно сидеть"}, rfq.Venue{Name: "Антикафе"}, "whatsapp", "администратор ответил")
	if err != nil {
		t.Fatal(err)
	}
	if q.Available != "yes" || q.Deposit != 10000 {
		t.Fatalf("quote=%+v", q)
	}
	if q.Followup == "" || !strings.Contains(q.Followup, "20:00") {
		t.Fatalf("the venue's counter-offer (different time) must survive in Followup, got %q", q.Followup)
	}
	// The brief Ziz sent the model still asked for 19:00 — a counter-offer
	// must not have rewritten what was actually requested.
	if len(llm.reqs) == 0 || !strings.Contains(llm.reqs[0].Messages[0].Content[0].Text, "19:00") {
		t.Fatal("brief time was not sent as originally agreed")
	}
}
