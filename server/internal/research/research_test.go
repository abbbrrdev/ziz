package research

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

// fakeModel dispatches by the single tool a research.* prompt always asks
// for, so concurrent subquestion calls (which arrive in no fixed order)
// each get an answer appropriate to their own prompt text.
type fakeModel struct {
	mu       sync.Mutex
	handlers map[string]func(userText string) (map[string]any, error)
	calls    map[string]int
	delayFor map[string]time.Duration // per-tool artificial delay, for timeout tests
}

func (m *fakeModel) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	toolName := req.Tools[0].Name
	if d := m.delayFor[toolName]; d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	m.mu.Lock()
	if m.calls == nil {
		m.calls = map[string]int{}
	}
	m.calls[toolName]++
	m.mu.Unlock()
	h, ok := m.handlers[toolName]
	if !ok {
		return nil, fmt.Errorf("unscripted tool %s", toolName)
	}
	var userText string
	if len(req.Messages) > 0 && len(req.Messages[0].Content) > 0 {
		userText = req.Messages[0].Content[0].Text
	}
	v, err := h(userText)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(v)
	return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", Name: toolName, Input: b}}}, nil
}

func (m *fakeModel) callCount(tool string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[tool]
}

func fourSubquestionsPlan(queryForEach string) map[string]any {
	subs := make([]map[string]any, 4)
	for i := range subs {
		subs[i] = map[string]any{"question": fmt.Sprintf("Подвопрос %d", i+1), "queries": []string{queryForEach}}
	}
	return map[string]any{"subquestions": subs}
}

func startPageServer(t *testing.T, pages map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if body, ok := pages[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunHappyPathPlanSearchReadAnswerSummary(t *testing.T) {
	page := startPageServer(t, map[string]string{
		"/a": "<html><body>Кофеен в Астане около 300, рынок растёт на 15% в год.</body></html>",
	})
	model := &fakeModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan": func(string) (map[string]any, error) { return fourSubquestionsPlan("q"), nil },
		"research_answer": func(userText string) (map[string]any, error) {
			if !strings.Contains(userText, "Источники:") {
				t.Errorf("answer prompt missing sources section: %q", userText)
			}
			return map[string]any{"answer": "В Астане около 300 кофеен [1]."}, nil
		},
		"research_summary": func(string) (map[string]any, error) {
			return map[string]any{"summary": "Рынок растёт."}, nil
		},
	}}
	search := func(_ context.Context, query string) ([]SearchResult, error) {
		return []SearchResult{{Title: "Статья", URL: page.URL + "/a", Snippet: "..."}}, nil
	}

	report, err := Run(context.Background(), Deps{Model: model, Search: search}, Request{Topic: "рынок кофеен в Астане"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary != "Рынок растёт." {
		t.Fatalf("summary = %q", report.Summary)
	}
	if len(report.Subreports) != 4 {
		t.Fatalf("subreports = %d, want 4", len(report.Subreports))
	}
	for _, sr := range report.Subreports {
		if !strings.Contains(sr.Answer, "[1]") {
			t.Errorf("subreport answer missing citation: %q", sr.Answer)
		}
	}
	// All 4 subquestions found the SAME url -> must be deduped to one source.
	if len(report.Sources) != 1 || report.Sources[0].N != 1 {
		t.Fatalf("sources = %+v, want exactly 1 deduped source", report.Sources)
	}
	if report.Partial {
		t.Fatal("expected a complete report")
	}
	if report.PagesFetched == 0 || report.SearchesUsed == 0 {
		t.Fatalf("budgets not recorded: searches=%d pages=%d", report.SearchesUsed, report.PagesFetched)
	}
}

func TestRunRecordsContradictionsFromModel(t *testing.T) {
	page := startPageServer(t, map[string]string{"/a": "<html><body>текст</body></html>"})
	model := &fakeModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan": func(string) (map[string]any, error) { return fourSubquestionsPlan("q"), nil },
		"research_answer": func(string) (map[string]any, error) {
			return map[string]any{"answer": "Источники расходятся в цифрах.", "contradictions": "[1] говорит 300, [2] говорит 500"}, nil
		},
		"research_summary": func(string) (map[string]any, error) {
			return map[string]any{"summary": "Есть противоречие."}, nil
		},
	}}
	search := func(_ context.Context, _ string) ([]SearchResult, error) {
		return []SearchResult{{Title: "A", URL: page.URL + "/a"}}, nil
	}
	report, err := Run(context.Background(), Deps{Model: model, Search: search}, Request{Topic: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sr := range report.Subreports {
		if sr.Contradictions == "" {
			t.Fatalf("expected a recorded contradiction, got %+v", sr)
		}
	}
}

func TestRunTimeoutProducesPartialReportWithSummary(t *testing.T) {
	model := &fakeModel{
		delayFor: map[string]time.Duration{"research_answer": 200 * time.Millisecond},
		handlers: map[string]func(string) (map[string]any, error){
			"research_plan":   func(string) (map[string]any, error) { return fourSubquestionsPlan("q"), nil },
			"research_answer": func(string) (map[string]any, error) { return map[string]any{"answer": "a"}, nil },
			"research_summary": func(string) (map[string]any, error) {
				return map[string]any{"summary": "Частичный вывод."}, nil
			},
		},
	}
	search := func(_ context.Context, _ string) ([]SearchResult, error) { return nil, nil }

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	report, err := Run(ctx, Deps{Model: model, Search: search}, Request{Topic: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Partial {
		t.Fatal("expected a partial report after the context timed out")
	}
	if report.Summary != "Частичный вывод." {
		t.Fatalf("summary = %q, want the summary step to still run on its own short deadline", report.Summary)
	}
	if report.ChatSummary() == "" || !strings.Contains(report.ChatSummary(), "частичный") {
		t.Fatalf("ChatSummary = %q, want a partial-report note", report.ChatSummary())
	}
}

func TestRunRespectsSearchBudget(t *testing.T) {
	var searchCalls int
	var mu sync.Mutex
	model := &fakeModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan": func(string) (map[string]any, error) {
			subs := make([]map[string]any, 8)
			for i := range subs {
				// 2 queries per subquestion * 8 = 16 searches if unbounded.
				subs[i] = map[string]any{"question": fmt.Sprintf("q%d", i), "queries": []string{"a", "b"}}
			}
			return map[string]any{"subquestions": subs}, nil
		},
		"research_answer":  func(string) (map[string]any, error) { return map[string]any{"answer": "a"}, nil },
		"research_summary": func(string) (map[string]any, error) { return map[string]any{"summary": "s"}, nil },
	}}
	search := func(_ context.Context, _ string) ([]SearchResult, error) {
		mu.Lock()
		searchCalls++
		mu.Unlock()
		return nil, nil
	}
	report, err := Run(context.Background(), Deps{Model: model, Search: search}, Request{Topic: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if report.SearchesUsed > MaxSearches {
		t.Fatalf("searches used = %d, want <= %d", report.SearchesUsed, MaxSearches)
	}
	mu.Lock()
	defer mu.Unlock()
	if searchCalls > MaxSearches {
		t.Fatalf("search called %d times, want <= %d (budget must stop extra calls)", searchCalls, MaxSearches)
	}
}

func TestRunIncludesComparisonTableFromSummary(t *testing.T) {
	model := &fakeModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan":   func(string) (map[string]any, error) { return fourSubquestionsPlan("q"), nil },
		"research_answer": func(string) (map[string]any, error) { return map[string]any{"answer": "a"}, nil },
		"research_summary": func(string) (map[string]any, error) {
			return map[string]any{"summary": "s", "table": map[string]any{
				"headers": []string{"Банк", "Ставка"}, "rows": [][]string{{"А", "15%"}, {"Б", "17%"}},
			}}, nil
		},
	}}
	search := func(_ context.Context, _ string) ([]SearchResult, error) { return nil, nil }
	report, err := Run(context.Background(), Deps{Model: model, Search: search}, Request{Topic: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.TableHeaders) != 2 || len(report.TableRows) != 2 {
		t.Fatalf("table = %+v / %+v", report.TableHeaders, report.TableRows)
	}
	spec := report.ToDocxSpec()
	foundTable := false
	for _, b := range spec.Blocks {
		if b.Type == "table" {
			foundTable = true
		}
	}
	if !foundTable {
		t.Fatal("expected a table block in the rendered docx spec")
	}
}
