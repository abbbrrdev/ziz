package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/research"
)

// toolRouterModel dispatches by the single tool name each research.* prompt
// asks for — unlike docs_generate_test.go's fakeGenModel (sequential),
// research's subquestions run concurrently in no fixed order, so the fake
// must answer based on which tool is being asked for, not call order.
type toolRouterModel struct {
	handlers map[string]func(userText string) (map[string]any, error)
}

func (m *toolRouterModel) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	toolName := req.Tools[0].Name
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

func fourSubquestionsResearchPlan() map[string]any {
	subs := make([]map[string]any, 4)
	for i := range subs {
		subs[i] = map[string]any{"question": fmt.Sprintf("Подвопрос %d", i+1), "queries": []string{"кофейни Астана"}}
	}
	return map[string]any{"subquestions": subs}
}

func waitForSend(t *testing.T, wa *fakeDocumentChannel) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if len(wa.sent) > 0 && len(wa.docsTo) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("research did not deliver in time: sent=%v docs=%v", wa.sent, wa.docsTo)
}

func TestResearchManagerStartDeliversSummaryAndDocx(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	docs := newDocManager(a, router{plugins: []Channel{wa}}, store)
	model := &toolRouterModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan": func(string) (map[string]any, error) { return fourSubquestionsResearchPlan(), nil },
		"research_answer": func(string) (map[string]any, error) {
			return map[string]any{"answer": "В Астане растёт число кофеен."}, nil
		},
		"research_summary": func(string) (map[string]any, error) {
			return map[string]any{"summary": "Рынок кофеен Астаны растёт."}, nil
		},
	}}
	noSearch := (*researchSearcher)(nil)
	m := newResearchManager(a, router{plugins: []Channel{wa}}, docs, model, noSearch, 25, 5*time.Second)

	if err := m.Start(context.Background(), "wa:1", research.Request{Topic: "рынок кофеен в Астане"}); err != nil {
		t.Fatal(err)
	}
	waitForSend(t, wa)
	if !strings.Contains(wa.sent[0], "Рынок кофеен Астаны растёт") {
		t.Fatalf("chat summary = %q", wa.sent[0])
	}
	if wa.docsTo[0] != "wa:1" || !strings.HasSuffix(wa.docsFilename[0], ".docx") {
		t.Fatalf("delivery = %q / %q", wa.docsTo[0], wa.docsFilename[0])
	}
}

func TestResearchManagerRejectsConcurrentStartForSameOwner(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	docs := newDocManager(a, router{plugins: []Channel{wa}}, store)
	blocked := make(chan struct{})
	model := &toolRouterModel{handlers: map[string]func(string) (map[string]any, error){
		"research_plan": func(string) (map[string]any, error) {
			<-blocked // hang until the test releases it, keeping the first run "active"
			return fourSubquestionsResearchPlan(), nil
		},
		"research_answer":  func(string) (map[string]any, error) { return map[string]any{"answer": "a"}, nil },
		"research_summary": func(string) (map[string]any, error) { return map[string]any{"summary": "s"}, nil },
	}}
	m := newResearchManager(a, router{plugins: []Channel{wa}}, docs, model, (*researchSearcher)(nil), 25, 5*time.Second)

	if err := m.Start(context.Background(), "wa:1", research.Request{Topic: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "wa:1", research.Request{Topic: "y"}); err == nil {
		t.Fatal("expected a second research_start for the same owner to be rejected")
	}
	close(blocked)
	waitForSend(t, wa)
}

func TestParseSearchResultsHandlesJSONAndFallback(t *testing.T) {
	jsonBody := `{"results":[{"title":"Кофейни","url":"https://example.kz/a","snippet":"..."}]}`
	out := parseSearchResults(jsonBody)
	if len(out) != 1 || out[0].URL != "https://example.kz/a" || out[0].Title != "Кофейни" {
		t.Fatalf("json parse = %+v", out)
	}

	textBody := "смотри https://example.kz/b.html и ещё https://example.kz/c"
	out = parseSearchResults(textBody)
	if len(out) != 2 {
		t.Fatalf("regex fallback = %+v", out)
	}
}

func TestNewResearchSearcherFindsConfiguredSearchServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if request.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": []mcp.Tool{{
				Name: "web_search",
				InputSchema: json.RawMessage(`{"type":"object","required":["objective","search_queries"],
					"properties":{"objective":{"type":"string"},"search_queries":{"type":"array","items":{"type":"string"}}}}`),
			}}}
		case "tools/call":
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": `{"results":[{"title":"A","url":"https://x.kz"}]}`}}}
		}
		response := map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": result}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer srv.Close()

	client := mcp.New("search", srv.URL, "")
	client.HTTP = srv.Client()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	searcher := newResearchSearcher([]agent.MCPServer{{Name: "search", Client: client, Tools: tools}})
	if searcher == nil {
		t.Fatal("expected a searcher for a configured search/web_search server")
	}
	results, err := searcher.Search(context.Background(), "кофейни Астана")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].URL != "https://x.kz" {
		t.Fatalf("results = %+v", results)
	}
}

func TestNewResearchSearcherNilWithoutSearchServer(t *testing.T) {
	if newResearchSearcher(nil) != nil {
		t.Fatal("expected nil without any MCP servers")
	}
}
