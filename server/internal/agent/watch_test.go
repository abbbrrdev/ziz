package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/watch"
)

type fakeWatchActions struct {
	created                       watch.Watch
	createErr                     error
	lastOwner, lastQuery, lastURL string
	lastPriceMin, lastPriceMax    float64
	lastCurrency, lastDirection   string
	lastThreshold                 float64

	list []watch.Watch

	cancelMatched []string
	cancelErr     error
}

func (f *fakeWatchActions) Create(_ context.Context, owner, query, url string, priceMin, priceMax float64) (watch.Watch, error) {
	f.lastOwner, f.lastQuery, f.lastURL, f.lastPriceMin, f.lastPriceMax = owner, query, url, priceMin, priceMax
	return f.created, f.createErr
}
func (f *fakeWatchActions) CreateNBKRate(_ context.Context, owner, query, currency string, threshold float64, direction string) (watch.Watch, error) {
	f.lastOwner, f.lastQuery = owner, query
	f.lastCurrency, f.lastThreshold, f.lastDirection = currency, threshold, direction
	return f.created, f.createErr
}
func (f *fakeWatchActions) List(string) []watch.Watch { return f.list }
func (f *fakeWatchActions) Cancel(string, string) ([]string, error) {
	return f.cancelMatched, f.cancelErr
}

// jsonLLM replies with a fixed string on every Create call — enough for the
// JudgeWatchItem tests, which only ever make one call.
type jsonLLM struct{ reply string }

func (l *jsonLLM) Create(context.Context, claude.Request) (*claude.Response, error) {
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: l.reply}}}, nil
}

func TestWatchCreateToolWithoutActionsErrors(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetWatchActions(nil) // registers the tool defs with no implementation behind them
	in := json.RawMessage(`{"query":"аренда","url":"https://example.test/feed.xml"}`)
	if _, err := a.toolIndex["watch_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); !errors.Is(err, errNoWatches) {
		t.Fatalf("err = %v, want errNoWatches", err)
	}
}

func TestWatchCreateToolPassesFieldsThrough(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{created: watch.Watch{Query: "аренда", Interval: watch.MinInterval}}
	a.SetWatchActions(fake)

	in := json.RawMessage(`{"query":"аренда 2 комнаты","url":"https://example.test/feed.xml","price_max":250000}`)
	out, err := a.toolIndex["watch_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastOwner != "tg:1" || fake.lastQuery != "аренда 2 комнаты" || fake.lastURL != "https://example.test/feed.xml" || fake.lastPriceMax != 250000 {
		t.Fatalf("fake received owner=%q query=%q url=%q priceMax=%v", fake.lastOwner, fake.lastQuery, fake.lastURL, fake.lastPriceMax)
	}
	res, ok := out.(map[string]any)
	if !ok || res["created"] != true {
		t.Fatalf("result = %#v", out)
	}
}

func TestWatchCreateToolCreatesNBKRateThreshold(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{created: watch.Watch{Query: "курс доллара выше 520", Interval: watch.MinInterval}}
	a.SetWatchActions(fake)

	in := json.RawMessage(`{"query":"следи за курсом доллара, скажи если выше 520","source":"nbk_rates","currency":"USD","threshold":520,"direction":"above"}`)
	if _, err := a.toolIndex["watch_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err != nil {
		t.Fatal(err)
	}
	if fake.lastOwner != "tg:1" || fake.lastCurrency != "USD" || fake.lastThreshold != 520 || fake.lastDirection != "above" {
		t.Fatalf("fake received owner=%q currency=%q threshold=%v direction=%q", fake.lastOwner, fake.lastCurrency, fake.lastThreshold, fake.lastDirection)
	}
}

func TestWatchCreateToolSurfacesStoreError(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{createErr: errors.New("слишком много наблюдений")}
	a.SetWatchActions(fake)
	in := json.RawMessage(`{"query":"аренда","url":"https://example.test/feed.xml"}`)
	if _, err := a.toolIndex["watch_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("store error must surface, not be swallowed")
	}
}

func TestWatchListToolReportsEmptyAndPopulated(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{}
	a.SetWatchActions(fake)

	out, err := a.toolIndex["watch_list"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if ws, ok := res["watches"].([]any); !ok || len(ws) != 0 {
		t.Fatalf("empty list = %#v", out)
	}

	fake.list = []watch.Watch{{Query: "аренда", Hits: 2}}
	out, err = a.toolIndex["watch_list"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res = out.(map[string]any)
	ws := res["watches"].([]map[string]any)
	if len(ws) != 1 || ws[0]["query"] != "аренда" || ws[0]["hits"] != 2 {
		t.Fatalf("populated list = %#v", ws)
	}
}

func TestWatchCancelToolAsksToDisambiguate(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{cancelMatched: []string{"аренда в Есиле", "аренда в Алмалы"}}
	a.SetWatchActions(fake)

	out, err := a.toolIndex["watch_cancel"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"query":"аренда"}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if res["cancelled"] != false {
		t.Fatalf("ambiguous match must not report cancelled:true: %#v", out)
	}
	matches := res["matches"].([]string)
	if len(matches) != 2 {
		t.Fatalf("matches = %v", matches)
	}
}

func TestWatchCancelToolSucceedsOnSingleMatch(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeWatchActions{cancelMatched: []string{"аренда в Есиле"}}
	a.SetWatchActions(fake)

	out, err := a.toolIndex["watch_cancel"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"query":"есиль"}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if res["cancelled"] != true || res["query"] != "аренда в Есиле" {
		t.Fatalf("result = %#v", out)
	}
}

func TestJudgeWatchItemParsesModelJSON(t *testing.T) {
	a, _ := newTestAgent(t, &jsonLLM{reply: `{"match": true, "reason": "без посредников, подходит"}`})
	match, reason, err := a.JudgeWatchItem(context.Background(), "без посредников", watch.Item{Title: "2-комн, Есиль", Description: "от собственника"})
	if err != nil {
		t.Fatal(err)
	}
	if !match || reason == "" {
		t.Fatalf("match=%v reason=%q", match, reason)
	}
}

func TestJudgeWatchItemHandlesCodeFencedJSON(t *testing.T) {
	a, _ := newTestAgent(t, &jsonLLM{reply: "```json\n{\"match\": false, \"reason\": \"через агентство\"}\n```"})
	match, _, err := a.JudgeWatchItem(context.Background(), "без посредников", watch.Item{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if match {
		t.Fatal("match must be false")
	}
}

func TestJudgeWatchItemRejectsUnparsableResponse(t *testing.T) {
	a, _ := newTestAgent(t, &jsonLLM{reply: "конечно, подходит!"})
	if _, _, err := a.JudgeWatchItem(context.Background(), "q", watch.Item{Title: "x"}); err == nil {
		t.Fatal("non-JSON model response must surface as an error, not a silent false")
	}
}
