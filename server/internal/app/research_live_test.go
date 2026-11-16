//go:build docgen_live

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/research"
)

// countingModel wraps a research.Model to total tokens/calls across a
// whole research run, purely for this live demo's measurement — задача
// 34's report asks for real token/time numbers, and claude.Response already
// carries usage per call.
type countingModel struct {
	inner          research.Model
	mu             sync.Mutex
	calls, in, out int
}

func (m *countingModel) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	resp, err := m.inner.Create(ctx, req)
	if err == nil {
		m.mu.Lock()
		m.calls++
		m.in += resp.Usage.InputTokens
		m.out += resp.Usage.OutputTokens
		m.mu.Unlock()
	}
	return resp, err
}

// defaultSearchMCP is the Parallel MCP server documented in .env.example;
// the live test can use it without a key, or with the configured API key.
const defaultSearchMCP = "https://mcp.parallel.ai/mcp"

// TestLiveResearchReport runs задача 34's real pipeline end to end — real
// cloud model, real web_search MCP call, real page fetches — and writes the
// resulting .docx to testdata/out/ (gitignored). Skips cleanly without
// OPENAI_API_KEY/ZIZ_MODEL in the environment (same convention as
// internal/docgenai's live_test.go); never prints either.
func TestLiveResearchReport(t *testing.T) {
	key := os.Getenv("OPENAI_API_KEY")
	model := os.Getenv("ZIZ_MODEL")
	if key == "" || model == "" {
		t.Skip("set OPENAI_API_KEY and ZIZ_MODEL to run this live demo (see docs/tasks/todo/task-34.md)")
	}
	cloudModel := &countingModel{inner: openai.New(key, model, "low")}

	searchURL := defaultSearchMCP
	if entry := os.Getenv("ZIZ_MCP_SERVERS"); entry != "" {
		for _, part := range strings.Split(entry, ",") {
			name, url, ok := strings.Cut(strings.TrimSpace(part), "=")
			if ok && strings.EqualFold(strings.TrimSpace(name), "search") {
				searchURL = strings.TrimSpace(url)
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	searchKey := os.Getenv("ZIZ_MCP_SEARCH_API_KEY")
	if searchKey == "" { // keep older local test setups working
		searchKey = os.Getenv("ZIZ_MCP_SEARCH_TOKEN")
	}
	client := mcp.New("search", searchURL, searchKey)
	if err := client.Initialize(ctx); err != nil {
		t.Skipf("search MCP server unreachable, skipping live demo: %v", err)
	}
	tools, err := client.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	searcher := newResearchSearcher([]agent.MCPServer{{Name: "search", Client: client, Tools: tools}})
	if searcher == nil {
		t.Skip("configured search MCP server has no web_search tool")
	}

	outDir := filepath.Join("testdata", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer runCancel()
	start := time.Now()
	report, err := research.Run(runCtx, research.Deps{Model: cloudModel, Search: searcher.Search}, research.Request{
		Topic: "рынок кофеен в Астане",
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("research.Run: %v (after %s)", err, elapsed)
	}
	t.Logf("research finished in %s: %d подвопросов, %d поисков, %d страниц, partial=%v",
		elapsed, len(report.Subreports), report.SearchesUsed, report.PagesFetched, report.Partial)
	t.Logf("model calls=%d input_tokens=%d output_tokens=%d total_tokens=%d",
		cloudModel.calls, cloudModel.in, cloudModel.out, cloudModel.in+cloudModel.out)

	data, err := docgen.RenderDocx(*report.ToDocxSpec(), report.Title)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(outDir, "astana-coffee-market.docx")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d bytes to %s", len(data), path)
}
