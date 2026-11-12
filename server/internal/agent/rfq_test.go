package agent

import (
	"context"
	"encoding/json"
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

func TestRequestQuotesNeedsExplicitYes(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeRFQActions{}
	a.SetRFQActions(f)
	in := json.RawMessage(`{"brief":{"date":"2026-11-14","time":"19:00","people":15},"venues":[{"name":"Первый"},{"name":"Второй"}]}`)
	_, err := runRequestQuotes(context.Background(), a, toolCtx{handle: "tg:1", userText: "пиши"}, in)
	if err == nil || f.called {
		t.Fatalf("unconfirmed request err=%v called=%v", err, f.called)
	}
	_, err = runRequestQuotes(context.Background(), a, toolCtx{handle: "tg:1", userText: "да, пиши им"}, in)
	if err != nil || !f.called || f.last.Owner != "tg:1" {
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
