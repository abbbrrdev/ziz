package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// scriptedLLM returns canned responses and records requests.
type scriptedLLM struct {
	resps []*claude.Response
	reqs  []claude.Request
}

func TestHandleGroupOnlyExposesSafeToolsAndKeepsPrivateHistoryOut(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Смотрю варианты"}}}}}
	a, st := newTestAgent(t, llm)
	if err := st.Remember("tg:42", "личный факт"); err != nil {
		t.Fatal(err)
	}
	message := group.Message{Channel: "telegram", GroupID: "tgg:-1001", Author: group.Author{ID: "tg:42", Name: "Аня"}, Text: "куда пойдём?", AddressedToZiz: true}
	if _, err := a.HandleGroup(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	request := llm.reqs[0]
	for _, tool := range request.Tools {
		if tool.Name == "remember" || tool.Name == "email_search" || tool.Name == "computer_task" {
			t.Fatalf("private tool %q exposed in group", tool.Name)
		}
	}
	if !strings.Contains(request.System[0].Text, "Аня") || strings.Contains(request.System[0].Text, "личный факт") {
		t.Fatalf("unsafe group prompt: %s", request.System[0].Text)
	}
	if got := st.User("tgg:-1001", 0).History; len(got) != 2 {
		t.Fatalf("group history = %#v", got)
	}
	if got := st.User("tg:42", 0).History; len(got) != 0 {
		t.Fatalf("author history was touched: %#v", got)
	}
}

func TestGroupRejectsPersonalToolEvenIfModelCallsIt(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: "remember", Input: json.RawMessage(`{"fact":"secret"}`)}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Напиши мне в личку"}}},
	}}
	a, st := newTestAgent(t, llm)
	_, err := a.HandleGroup(context.Background(), group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аня"}, Text: "запомни", AddressedToZiz: true})
	if err != nil {
		t.Fatal(err)
	}
	result := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]
	if !result.IsError || !strings.Contains(result.Content, "личный") {
		t.Fatalf("result = %#v", result)
	}
	if facts := st.User("tgg:1", 0).Facts; len(facts) != 0 {
		t.Fatalf("facts = %#v", facts)
	}
}

func (s *scriptedLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	s.reqs = append(s.reqs, r)
	resp := s.resps[0]
	s.resps = s.resps[1:]
	return resp, nil
}

// sysText joins every block of a request's System — persona.go now splits
// it into a cached static prefix and an uncached dynamic suffix (see
// buildSystemBlocks), so a test checking for one piece of content must not
// assume it all lives in block 0 the way the single-block prompt used to.
func sysText(sys []claude.Block) string {
	var b strings.Builder
	for _, blk := range sys {
		b.WriteString(blk.Text)
	}
	return b.String()
}

func newTestAgent(t *testing.T, llm LLM) (*Agent, *store.Store) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	a := New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	a.now = func() time.Time { return time.Date(2026, 11, 3, 21, 0, 0, 0, loc) }
	return a, st
}

// newTestAgentWithData is like newTestAgent but points weather and rates at
// httptest doubles returning fixed facts, for tests that exercise those tools.
func newTestAgentWithData(t *testing.T, llm LLM) (*Agent, *store.Store) {
	a, st := newTestAgent(t, llm)

	wsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forecast":
			w.Write([]byte(`{"daily":{"temperature_2m_max":[6.9],"temperature_2m_min":[-2.3],"precipitation_sum":[0.0],"windspeed_10m_max":[15.6]}}`))
		case "/air-quality":
			w.Write([]byte(`{"current":{"pm2_5":7.3,"european_aqi":25}}`))
		}
	}))
	t.Cleanup(wsrv.Close)
	a.weather = &weather.Client{HTTP: wsrv.Client(), ForecastURL: wsrv.URL + "/forecast", AirQualityURL: wsrv.URL + "/air-quality"}

	rsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss><channel>
			<item><title>USD</title><description>452.91</description><quant>1</quant><change>-0.35</change></item>
			<item><title>EUR</title><description>509.43</description><quant>1</quant><change>+2.73</change></item>
			<item><title>RUB</title><description>5.53</description><quant>1</quant><change>-0.05</change></item>
		</channel></rss>`))
	}))
	t.Cleanup(rsrv.Close)
	a.rates = &rates.Client{HTTP: rsrv.Client(), FeedURL: rsrv.URL}

	return a, st
}

func TestToolLoopRemembersAndSchedules(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "text", Text: "щас"},
			{Type: "tool_use", ID: "t1", Name: "remember", Input: json.RawMessage(`{"fact":"зовут Рауан"}`)},
			{Type: "tool_use", ID: "t2", Name: "set_reminder", Input: json.RawMessage(`{"at":"2026-11-04 07:00","text":"подъём, зал ждёт 💪"}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Запомнил, Рауан!\n---\nЗавтра в 7 напомню про зал"}}},
	}}
	a, st := newTestAgent(t, llm)

	replies, err := a.Handle(context.Background(), "+77713061616", "я Рауан, разбуди меня в зал в 7")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 2 || replies[1] != "Завтра в 7 напомню про зал" {
		t.Fatalf("replies: %q", replies)
	}

	// Second call must carry the tool results back to the model.
	second := llm.reqs[1].Messages
	last := second[len(second)-1]
	if last.Role != "user" || len(last.Content) != 2 || last.Content[0].Type != "tool_result" || last.Content[0].IsError {
		t.Fatalf("tool results not returned: %+v", last)
	}

	u := st.User("+77713061616", 1)
	if len(u.Facts) != 1 || u.Facts[0] != "зовут Рауан" || len(u.History) != 2 {
		t.Fatalf("user state: %+v", u)
	}
	rem := st.PendingReminders("+77713061616")
	if len(rem) != 1 || rem[0].At.UTC().Hour() != 2 { // 07:00 Almaty = 02:00 UTC
		t.Fatalf("reminder: %+v", rem)
	}

	// The memory now shows up in the system prompt.
	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}}}
	if _, err := a.Handle(context.Background(), "+77713061616", "ещё раз"); err != nil {
		t.Fatal(err)
	}
	sys := sysText(llm.reqs[2].System)
	if !strings.Contains(sys, "зовут Рауан") {
		t.Fatal("fact missing from system prompt")
	}
	if msgs := llm.reqs[2].Messages; len(msgs) != 3 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("history not replayed: %+v", msgs)
	}
}

func TestPastReminderIsToolError(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "tool_use", ID: "t1", Name: "set_reminder", Input: json.RawMessage(`{"at":"2026-11-03 08:00","text":"x"}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "это время уже прошло"}}},
	}}
	a, _ := newTestAgent(t, llm)
	if _, err := a.Handle(context.Background(), "u", "напомни"); err != nil {
		t.Fatal(err)
	}
	res := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]
	if !res.IsError || !strings.Contains(res.Content, "past") {
		t.Fatalf("expected error result, got %+v", res)
	}
}

func TestSplitBubbles(t *testing.T) {
	got := SplitBubbles("раз\n---\nдва\n---\n")
	if len(got) != 2 || got[0] != "раз" || got[1] != "два" {
		t.Fatalf("%q", got)
	}
	if got := SplitBubbles("одно"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

func TestHistoryAlternates(t *testing.T) {
	h := []store.Turn{{Role: "assistant", Text: "напоминание"}, {Role: "user", Text: "a"}, {Role: "user", Text: "b"}, {Role: "assistant", Text: "c"}, {Role: "assistant", Text: "⏰"}, {Role: "user", Text: "dangling"}}
	m := historyMessages(h)
	if len(m) != 2 || m[0].Content[0].Text != "a\nb" || m[1].Content[0].Text != "c\n⏰" {
		t.Fatalf("%+v", m)
	}
}

func TestCityUnknownThenLearned(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "tool_use", ID: "c1", Name: "set_city", Input: json.RawMessage(`{"city":"Шымкенте"}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Понял, ты в Шымкенте"}}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}},
	}}
	a, st := newTestAgent(t, llm)
	if _, err := a.Handle(context.Background(), "wa:1", "я в шымкенте"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sysText(llm.reqs[0].System), "not yet KNOWN") {
		t.Fatal("new user: prompt must say the city is unknown")
	}
	if u := st.User("wa:1", 0); u.City != 18 {
		t.Fatalf("city = %d, want 18 (Шымкент)", u.City)
	}
	if _, err := a.Handle(context.Background(), "wa:1", "что в кино?"); err != nil {
		t.Fatal(err)
	}
	if sys := sysText(llm.reqs[2].System); !strings.Contains(sys, "Шымкент (remembered)") {
		t.Fatalf("prompt must carry the learned city:\n%s", sys)
	}
}

func TestGetWeatherTool(t *testing.T) {
	a, _ := newTestAgentWithData(t, nil)
	tc := toolCtx{handle: "u", city: 1, now: a.now()}
	out, err := runGetWeather(context.Background(), a, tc, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["city"] != "Астана" || m["temp_max_c"] != 6.9 || m["pm2_5"] != 7.3 || m["european_aqi"] != 25 {
		t.Fatalf("%+v", m)
	}
}

func TestGetWeatherToolUnknownCity(t *testing.T) {
	a, _ := newTestAgentWithData(t, nil)
	tc := toolCtx{handle: "u", city: 1, now: a.now()}
	if _, err := runGetWeather(context.Background(), a, tc, json.RawMessage(`{"city":"Москва"}`)); err == nil {
		t.Fatal("expected error for a city not on kino.kz")
	}
}

func TestGetRatesTool(t *testing.T) {
	a, _ := newTestAgentWithData(t, nil)
	tool := a.toolIndex["get_rates"]
	out, err := tool.run(context.Background(), a, toolCtx{}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	rs := out.(map[string]rates.Rate)
	if rs["USD"].KZT != 452.91 || rs["EUR"].Change != 2.73 {
		t.Fatalf("%+v", rs)
	}
}

func TestSetBriefingTool(t *testing.T) {
	a, st := newTestAgentWithData(t, nil)
	tool := a.toolIndex["set_briefing"]
	tc := toolCtx{handle: "u1"}

	if _, err := tool.run(context.Background(), a, tc, json.RawMessage(`{"time":"08:00"}`)); err != nil {
		t.Fatal(err)
	}
	if u := st.User("u1", 0); u.BriefingTime != "08:00" {
		t.Fatalf("briefing time = %q", u.BriefingTime)
	}

	if _, err := tool.run(context.Background(), a, tc, json.RawMessage(`{"time":"off"}`)); err != nil {
		t.Fatal(err)
	}
	if u := st.User("u1", 0); u.BriefingTime != "" {
		t.Fatalf("briefing should be off, got %q", u.BriefingTime)
	}
}

// fakeBriefingSender records SendBriefingNow calls (bug 2: "пришли брифинг"
// without a time must deliver it immediately via send_briefing_now, not
// set_briefing).
type fakeBriefingSender struct {
	calls []string
	err   error
}

func (f *fakeBriefingSender) SendBriefingNow(_ context.Context, handle string) error {
	f.calls = append(f.calls, handle)
	return f.err
}

func TestSendBriefingNowToolUsesSender(t *testing.T) {
	a, st := newTestAgentWithData(t, nil)
	if err := st.SetCity("u1", 1); err != nil {
		t.Fatal(err)
	}
	sender := &fakeBriefingSender{}
	a.SetBriefingSender(sender)

	out, err := a.toolIndex["send_briefing_now"].run(context.Background(), a, toolCtx{handle: "u1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 1 || sender.calls[0] != "u1" {
		t.Fatalf("sender.calls = %v", sender.calls)
	}
	res, ok := out.(map[string]any)
	if !ok || res["sent"] != true {
		t.Fatalf("result = %#v, want sent:true", out)
	}
}

// TestSendBriefingNowToolFallsBackWithoutSender covers `ziz chat`/tests
// where no app-level BriefingSender is wired: the tool must still work by
// composing the text itself rather than erroring out.
func TestSendBriefingNowToolFallsBackWithoutSender(t *testing.T) {
	a, st := newTestAgentWithData(t, &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Утро! +6, доллар чуть просел."}}},
	}})
	if err := st.SetCity("u1", 1); err != nil {
		t.Fatal(err)
	}

	out, err := a.toolIndex["send_briefing_now"].run(context.Background(), a, toolCtx{handle: "u1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res, ok := out.(map[string]any)
	if !ok || res["text"] != "Утро! +6, доллар чуть просел." {
		t.Fatalf("result = %#v", out)
	}
}

func TestBriefingOfferedTool(t *testing.T) {
	a, st := newTestAgentWithData(t, nil)
	tool := a.toolIndex["briefing_offered"]
	if _, err := tool.run(context.Background(), a, toolCtx{handle: "u1"}, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if u := st.User("u1", 0); !u.BriefingOffered {
		t.Fatal("should be marked offered")
	}
}

func TestBriefingComposesFromFactsAndTodaysReminders(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Утро! В Астане +6, воздух чистый. Доллар чуть просел. В 10 у тебя пара."}}},
	}}
	a, st := newTestAgentWithData(t, llm)
	if err := st.SetCity("u1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddReminder("u1", a.now(), "в 10 у тебя пара"); err != nil {
		t.Fatal(err)
	}

	text, err := a.Briefing(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if text != "Утро! В Астане +6, воздух чистый. Доллар чуть просел. В 10 у тебя пара." {
		t.Fatalf("%q", text)
	}

	prompt := llm.reqs[0].Messages[0].Content[0].Text
	for _, want := range []string{"Астана", "PM2.5", "USD", "EUR", "RUB", "🌤 Погода", "💱 Курсы", "📅 Сегодня", "в 10 у тебя пара"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

// TestBriefingWidgetSkipsTheModel checks the task-14 widget path returns the
// same structured facts as the text briefing's prompt, but without ever
// calling the LLM (no extra request recorded).
func TestBriefingWidgetSkipsTheModel(t *testing.T) {
	llm := &scriptedLLM{}
	a, st := newTestAgentWithData(t, llm)
	if err := st.SetCity("u1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddReminder("u1", a.now(), "в 10 у тебя пара"); err != nil {
		t.Fatal(err)
	}

	data, err := a.BriefingWidget(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(llm.reqs) != 0 {
		t.Fatal("BriefingWidget must not call the model")
	}
	if data.Date == "" {
		t.Fatal("no date")
	}
	headers := map[string]bool{}
	for _, s := range data.Sections {
		headers[s.Header] = true
	}
	if !headers["🌤 Погода"] || !headers["💱 Курсы"] || !headers["📅 Сегодня"] {
		t.Fatalf("sections = %+v", data.Sections)
	}
}

func TestSystemPromptOffersBriefingOnce(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}},
	}}
	a, st := newTestAgent(t, llm)
	if _, err := a.Handle(context.Background(), "u1", "привет"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sysText(llm.reqs[0].System), "briefing_offered") {
		t.Fatal("prompt should nudge Ziz to offer the briefing once")
	}

	if err := st.MarkBriefingOffered("u1"); err != nil {
		t.Fatal(err)
	}
	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}}}
	if _, err := a.Handle(context.Background(), "u1", "ещё раз"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sysText(llm.reqs[1].System), "briefing_offered") {
		t.Fatal("must not nudge again once already offered")
	}

	if err := st.SetBriefingTime("u1", "08:00"); err != nil {
		t.Fatal(err)
	}
	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "ок"}}}}
	if _, err := a.Handle(context.Background(), "u1", "ещё раз"); err != nil {
		t.Fatal(err)
	}
	if sys := sysText(llm.reqs[2].System); !strings.Contains(sys, "The morning briefing is on for 08:00") {
		t.Fatalf("prompt should state the briefing is on:\n%s", sys)
	}
}

// fakeMCPServer is a minimal MCP server for agent-level wiring tests.
func fakeMCPServer(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": []mcp.Tool{
				{Name: "web_search", Description: "search the web", InputSchema: json.RawMessage(`{"type":"object","properties":{"search_queries":{"type":"array"}}}`)},
			}}
		case "tools/call":
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": `{"results":["Chaplin MEGA: 10:00-23:00"]}`}}}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, *req.ID, mustJSON(t, result))
	}))
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMCPToolIsPrefixedAndDispatched(t *testing.T) {
	srv := fakeMCPServer(t)
	defer srv.Close()
	cli := mcp.New("search", srv.URL, "")
	cli.HTTP = srv.Client() // local httptest is intentionally blocked in production.
	if err := cli.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	tools, err := cli.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "tool_use", ID: "t1", Name: "search__web_search", Input: json.RawMessage(`{"objective":"часы работы кинотеатра","search_queries":["Chaplin MEGA часы работы"]}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Chaplin MEGA работает с 10 до 23"}}},
	}}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	a := New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, slog.New(slog.NewTextHandler(io.Discard, nil)),
		[]MCPServer{{Name: "search", Client: cli, Tools: tools}})

	if _, ok := a.toolIndex["search__web_search"]; !ok {
		t.Fatalf("expected a prefixed tool, got %v", a.toolDefs)
	}

	replies, err := a.Handle(context.Background(), "u1", "когда открывается Chaplin MEGA?")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 1 || replies[0] != "Chaplin MEGA работает с 10 до 23" {
		t.Fatalf("replies: %q", replies)
	}

	result := llm.reqs[1].Messages[len(llm.reqs[1].Messages)-1].Content[0]
	if result.IsError || !strings.Contains(result.Content, "Chaplin MEGA: 10:00-23:00") {
		t.Fatalf("tool result not passed through: %+v", result)
	}
}

// TestHandleSkipsThumbsUpFallbackAfterShowOptions is the regression test for
// show_options/ask_choice sending a "👍" filler bubble right after the card
// itself: both tools explicitly tell the model not to add anything else, so
// its own text reply comes back empty — Handle must not treat that as "model
// said nothing" when a card already went out this turn.
func TestHandleSkipsThumbsUpFallbackAfterShowOptions(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "tool_use", Content: []claude.Block{
			{Type: "tool_use", ID: "t1", Name: "show_options", Input: json.RawMessage(`{"title":"Сеансы","items":[
				{"title":"10:00 · Dostar Cinema","choice":"10:00 · Dostar Cinema","url":"https://kino.kz/buy/1"},
				{"title":"11:00 · Arman","choice":"11:00 · Arman","url":"https://kino.kz/buy/2"}
			]}`)},
		}},
		{StopReason: "end_turn", Content: []claude.Block{}},
	}}
	a, st := newTestAgent(t, llm)
	fake := &fakeRichActions{}
	a.SetRichActions(fake)

	replies, err := a.Handle(context.Background(), "u1", "хочу в кино")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %q, want none — the card is the reply", replies)
	}
	if fake.n != 1 {
		t.Fatalf("show_options called %d times, want 1", fake.n)
	}

	// Regression: the next turn (the person's button choice, echoed back as
	// a plain message) must still see each option's buy_url in history —
	// without it, the model can't resolve the choice and re-queries kino
	// instead, looping on time/cinema questions forever (see commit message).
	history := st.User("u1", 0).History
	if n := len(history); n != 2 {
		t.Fatalf("history = %#v, want 2 turns", history)
	}
	last := history[len(history)-1].Text
	if !strings.Contains(last, "https://kino.kz/buy/1") || !strings.Contains(last, "https://kino.kz/buy/2") {
		t.Fatalf("history last turn = %q, want it to carry the shown options' URLs forward", last)
	}
}

// TestHandleAddsLanguageReminderForAnyLanguage replaces the old per-language
// detection test (Reply in English / Отвечай на русском / Жауапты қазақ
// тілінде): langReminder now names no specific language and no closed list
// at all, so the exact same reminder block goes out regardless of what
// language the person's message used — English here, Turkish in the
// second call — there's nothing to detect, so there's nothing it can get
// wrong for a language Ziz was never told about.
func TestHandleAddsLanguageReminderForAnyLanguage(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{
		{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Sure thing!"}}},
	}}
	a, _ := newTestAgent(t, llm)

	if _, err := a.Handle(context.Background(), "u1", "Hello! Find me some movie tickets."); err != nil {
		t.Fatal(err)
	}
	const want = "exact same language as the person's very last message"
	if sys := sysText(llm.reqs[0].System); !strings.Contains(sys, want) {
		t.Fatalf("system prompt missing the language reminder: %q", sys)
	}

	llm.resps = []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Tabii ki!"}}}}
	if _, err := a.Handle(context.Background(), "u1", "Merhaba! Sinema bileti bulabilir misin?"); err != nil {
		t.Fatal(err)
	}
	if sys := sysText(llm.reqs[1].System); !strings.Contains(sys, want) {
		t.Fatalf("the reminder must not depend on detecting a specific language (Turkish here): %q", sys)
	}
}
