package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/mcp"
	llmrouter "github.com/rauan/ziz/internal/router"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeGenModel scripts one tool_use response per call, mirroring
// docgenai's own test fakes — Generate makes 1 plan call + 1 fill call per
// slide/section/sheet.
type fakeGenModel struct {
	responses []func() (*claude.Response, error)
}

func (m *fakeGenModel) Create(_ context.Context, _ claude.Request) (*claude.Response, error) {
	if len(m.responses) == 0 {
		return nil, context.DeadlineExceeded
	}
	fn := m.responses[0]
	m.responses = m.responses[1:]
	return fn()
}

func toolCallResp(name string, v any) func() (*claude.Response, error) {
	return func() (*claude.Response, error) {
		b, _ := json.Marshal(v)
		return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", Name: name, Input: b}}}, nil
	}
}

func TestDocManagerGenerateDeliversDocumentAndNotifiesProgress(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)
	model := &fakeGenModel{responses: []func() (*claude.Response, error){
		toolCallResp("doc_plan", map[string]any{"title": "Луна", "slides": []map[string]any{{"layout": "title", "topic": "t"}}}),
		toolCallResp("doc_fill", map[string]any{"title": "Луна", "subtitle": "Наш спутник"}),
	}}
	m.SetGenerate(genModels{normal: model, factual: model}, nil)
	var notified []string
	m.SetProgressNotify(func(_ context.Context, _, text string) { notified = append(notified, text) })

	res, err := m.Generate(context.Background(), "wa:1", agent.GenerateRequest{Kind: "pptx", Topic: "Луна", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "pptx" || res.URL == "" {
		t.Fatalf("result = %+v", res)
	}
	if len(notified) != 1 || !strings.Contains(notified[0], "презентацию") {
		t.Fatalf("notified = %v", notified)
	}
	if len(wa.docsTo) != 1 {
		t.Fatalf("expected the generated file to be delivered, deliveries=%d", len(wa.docsTo))
	}
}

func TestDocManagerGenerateDoesNotRepeatProgressForSameTurn(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)
	responses := []func() (*claude.Response, error){
		toolCallResp("doc_plan", map[string]any{"title": "Луна", "slides": []map[string]any{{"layout": "title", "topic": "t"}}}),
		toolCallResp("doc_fill", map[string]any{"title": "Луна", "subtitle": "Наш спутник"}),
	}
	model := &fakeGenModel{responses: append(responses, responses...)}
	m.SetGenerate(genModels{normal: model, factual: model}, nil)
	var notified []string
	m.SetProgressNotify(func(_ context.Context, _, text string) { notified = append(notified, text) })
	ctx := claude.WithTurn(context.Background())
	req := agent.GenerateRequest{Kind: "pptx", Topic: "Луна", Size: 1}
	for range 2 {
		if _, err := m.Generate(ctx, "wa:1", req); err != nil {
			t.Fatal(err)
		}
	}
	if len(notified) != 1 {
		t.Fatalf("duplicate doc_generate must send progress once, got %v", notified)
	}
}

func TestDocManagerGenerateWithoutSetGenerateFails(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	if _, err := m.Generate(context.Background(), "wa:1", agent.GenerateRequest{Kind: "pptx", Topic: "x"}); err == nil {
		t.Fatal("expected an error when SetGenerate was never called")
	}
}

func TestDocManagerGenerateRejectsUnknownKind(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	m.SetGenerate(genModels{normal: &fakeGenModel{}}, nil)
	if _, err := m.Generate(context.Background(), "wa:1", agent.GenerateRequest{Kind: "pdf", Topic: "x"}); err == nil {
		t.Fatal("expected an error for an unknown kind")
	}
}

func TestNewGenModelsFallsBackToCloudModeWithoutLocalConfigured(t *testing.T) {
	cfg := &config.Config{Provider: config.ProviderOpenAI, APIKey: "k", Model: "m", DocsGenModel: "auto", DocsGenTimeout: time.Second}
	gen := newGenModels(cfg, testLogger())
	r, ok := gen.normal.(*llmrouter.Router)
	if !ok {
		t.Fatalf("normal = %T, want *router.Router", gen.normal)
	}
	if r.Mode != llmrouter.ModeCloud {
		t.Fatalf("mode = %q, want cloud (no ZIZ_LOCAL_URL configured)", r.Mode)
	}
	if gen.commons != nil {
		t.Fatal("commons must be nil without ZIZ_DOCS_IMAGES=on")
	}
}

func TestNewGenModelsRespectsExplicitLocalAndCloudModes(t *testing.T) {
	cfg := &config.Config{Provider: config.ProviderOpenAI, APIKey: "k", Model: "m", LocalURL: "http://x/v1", LocalModel: "qwen3", DocsGenModel: "cloud", DocsGenTimeout: time.Second}
	gen := newGenModels(cfg, testLogger())
	r := gen.normal.(*llmrouter.Router)
	if r.Mode != llmrouter.ModeCloud {
		t.Fatalf("mode = %q, want cloud (ZIZ_DOCS_GEN_MODEL=cloud)", r.Mode)
	}

	cfg.DocsGenModel = "local"
	gen = newGenModels(cfg, testLogger())
	r = gen.normal.(*llmrouter.Router)
	if r.Mode != llmrouter.ModeLocal {
		t.Fatalf("mode = %q, want local", r.Mode)
	}
}

func TestDocFactSearcherCallsWebSearchAndReturnsText(t *testing.T) {
	var gotArgs map[string]json.RawMessage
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
			var call struct {
				Name      string                     `json:"name"`
				Arguments map[string]json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(request.Params, &call)
			gotArgs = call.Arguments
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": "Луна — спутник Земли, диаметр 3474 км."}}}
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
	searcher := newDocFactSearcher([]agent.MCPServer{{Name: "search", Client: client, Tools: tools}})
	if searcher == nil {
		t.Fatal("expected a searcher for a configured search/web_search MCP server")
	}
	facts := searcher.Facts(context.Background(), "Луна", "размер и состав")
	if !strings.Contains(facts, "3474") {
		t.Fatalf("facts = %q", facts)
	}
	var queries []string
	_ = json.Unmarshal(gotArgs["search_queries"], &queries)
	if len(queries) != 1 || !strings.Contains(queries[0], "Луна") {
		t.Fatalf("search_queries = %v", queries)
	}
}

func TestDocFactSearcherNilWithoutSearchServer(t *testing.T) {
	if newDocFactSearcher(nil) != nil {
		t.Fatal("expected nil without any MCP servers")
	}
	if got := (*docFactSearcher)(nil).Facts(context.Background(), "x", "y"); got != "" {
		t.Fatalf("Facts on nil searcher = %q, want empty", got)
	}
}
