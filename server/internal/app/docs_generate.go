package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docgenai"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/openai"
	llmrouter "github.com/rauan/ziz/internal/router"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/wikimedia"
)

// genModels is задача 30b's dedicated model setup for doc_generate — two
// *router.Router instances (normal and a lower-temperature one for factual
// topics) separate from the main chat's router: its own ZIZ_DOCS_GEN_MODEL
// (local/cloud/auto) and ZIZ_DOCS_GEN_TIMEOUT, not the chat's ZIZ_ROUTER/
// ZIZ_LOCAL_TIMEOUT. commons is nil unless ZIZ_DOCS_IMAGES=on.
type genModels struct {
	normal, factual docgenai.Model
	commons         *wikimedia.Client
}

// newGenModels builds genModels from config — called once, from
// registerDocsRoutes, same timing as the rest of задача 30's wiring.
func newGenModels(cfg *config.Config, log *slog.Logger, meters ...*usage.Recorder) genModels {
	var meter *usage.Recorder
	if len(meters) > 0 {
		meter = meters[0]
	}
	cloud := buildCloudModel(cfg, meter)
	mode := llmrouter.ModeLocalFirst
	switch strings.ToLower(cfg.DocsGenModel) {
	case "local":
		mode = llmrouter.ModeLocal
	case "cloud":
		mode = llmrouter.ModeCloud
	}
	normalLocal, factualLocal := buildLocalModel(cfg, 0.4, meter), buildLocalModel(cfg, 0.2, meter)
	if normalLocal == nil {
		mode = llmrouter.ModeCloud // no local model configured at all — ZIZ_DOCS_GEN_MODEL=local would just fail every call
	}
	newRouter := func(local docgenai.Model) docgenai.Model {
		return &llmrouter.Router{
			Local: local, Cloud: cloud, Mode: mode, Timeout: cfg.DocsGenTimeout,
			MaxLocalStep: 1 << 20, MaxInput: 1 << 20, Log: log, // неограниченные шаги/длина — эскалация только по таймауту/ошибке
		}
	}
	g := genModels{normal: newRouter(normalLocal), factual: newRouter(factualLocal)}
	if cfg.DocsImages {
		g.commons = wikimedia.New()
	}
	return g
}

// buildCloudModel mirrors main.go's cloudLLM (same APIKey/Model/Provider) —
// duplicated rather than exported, задача 30b deliberately avoids touching
// main.go/serve.go while an unrelated session (задача 32) is mid-refactor
// there; this is four lines, not worth the risk of a shared-file conflict.
func buildCloudModel(cfg *config.Config, meter *usage.Recorder) docgenai.Model {
	if cfg.Provider == config.ProviderOpenAI {
		return usage.WrapModel(openai.New(cfg.APIKey, cfg.Model, cfg.Reasoning), meter, "openai", cfg.Model)
	}
	return usage.WrapModel(claude.New(cfg.APIKey, cfg.Model), meter, "anthropic", cfg.Model)
}

func buildLocalModel(cfg *config.Config, temperature float64, meter *usage.Recorder) docgenai.Model {
	if cfg.LocalURL == "" || cfg.LocalModel == "" {
		return nil
	}
	lc := local.New(cfg.LocalURL, cfg.LocalModel)
	lc.APIKey, lc.NoThink, lc.Temperature = cfg.LocalKey, cfg.LocalNoThink, temperature
	return usage.WrapModel(lc, meter, "local", cfg.LocalModel)
}

// SetGenerate wires задача 30b's generation deps into an already-built
// docManager — called once from registerDocsRoutes, after newDocManager,
// so doc_generate (unlike doc_create/update/get/list/delete, always
// available once ZIZ_DOCS=on) can be entirely absent-safe to construct.
func (m *docManager) SetGenerate(gen genModels, search *docFactSearcher) {
	m.gen, m.search = gen, search
}

func progressText(kind docgen.Kind) string {
	switch kind {
	case docgen.Pptx:
		return "Делаю презентацию, это займёт минуту."
	case docgen.Xlsx:
		return "Делаю таблицу, это займёт минуту."
	default:
		return "Делаю документ, это займёт минуту."
	}
}

func documentProgressKey(owner string, req agent.GenerateRequest) string {
	return strings.Join([]string{owner, req.Kind, req.Topic, req.Details, fmt.Sprint(req.Size), req.Audience, req.Language}, "\x00")
}

// Generate implements agent.DocsActions.Generate (задача 30b): writes the
// document's content through internal/docgenai, then delivers it exactly
// like Create (same per-owner limit, same TTL, same chat delivery).
func (m *docManager) Generate(ctx context.Context, owner string, req agent.GenerateRequest) (agent.DocResult, error) {
	ctx = usage.With(ctx, owner, usage.FeatureDocs)
	kind := docgen.Kind(req.Kind)
	switch kind {
	case docgen.Xlsx, docgen.Docx, docgen.Pptx:
	default:
		return agent.DocResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] doc_generate: unknown document type %q", req.Kind)
	}
	if m.gen.normal == nil {
		return agent.DocResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] doc_generate not configured")
	}
	// The same tool call can be emitted twice by the model in one turn. The
	// document generation may still run again (and return its own result), but
	// the transient “Делаю…” message must never duplicate in the chat.
	if turn := claude.TurnFrom(ctx); turn == nil || turn.MarkDocumentProgress(documentProgressKey(owner, req)) {
		m.notifyProgress(ctx, owner, progressText(kind))
	}

	// A single Turn shared by every plan/fill call in this one document: the
	// first local timeout/error sticks (claude.Turn.Cloud), so a 60-second
	// local attempt only ever happens once per document, not once per slide
	// (see docs/tasks/30b-doc-generate.md's measurements for why that matters
	// on this deployment's CPU-only Qwen).
	ctx = claude.WithTurn(ctx)

	var facts string
	if m.a.cfg.DocsFactcheck && docgenai.IsFactualTopic(req.Topic, req.Details) {
		facts = m.search.Facts(ctx, req.Topic, req.Details)
	}
	deps := docgenai.Deps{Model: m.gen.normal, FactualModel: m.gen.factual, Facts: facts, Images: m.imagesFor(owner)}
	dreq := docgenai.Request{Kind: kind, Topic: req.Topic, Details: req.Details, Size: req.Size, Audience: req.Audience, Language: req.Language}
	result, err := docgenai.Generate(ctx, deps, dreq)
	if err != nil {
		return agent.DocResult{}, err
	}
	return m.Create(ctx, owner, result.Title, result.Spec)
}

// imagesFor binds Wikimedia search to a docstore photo_id for one owner —
// kept per-call (not stored on genModels, which has no owner) so the
// resulting photo lands in that owner's own 24h pending-photo cache,
// exactly like a photo the person sent in chat (задача 30, docstore.go).
func (m *docManager) imagesFor(owner string) docgenai.ImageProvider {
	if m.gen.commons == nil {
		return nil
	}
	return docgenai.ImageProviderFunc(func(ctx context.Context, query string) (string, string, bool, error) {
		img, ok, err := m.gen.commons.Search(ctx, query)
		if err != nil || !ok {
			return "", "", false, err
		}
		id, err := m.store.RememberPhoto(owner, img.Bytes, img.MIME)
		if err != nil {
			return "", "", false, err
		}
		return id, img.Attribution, true, nil
	})
}

// ---- fact-check: a direct MCP call, bypassing the main model entirely ----

// docFactSearcher reuses photo_shop_mcp.go's webSearchInput/parseWebSearchInput
// (same package, unexported) to call the configured "search" MCP server's
// web_search tool directly — задача 30b's 1-2 fact-check calls before
// planning a factual document, independent of newMCPPhotoShopper's own
// product-search arguments.
type docFactSearcher struct {
	client searchToolCaller
	input  webSearchInput
}

// newDocFactSearcher returns nil (not an error) when no "search" MCP server
// with a web_search tool is configured — fact-check is an improvement, not
// a requirement (ZIZ_DOCS_FACTCHECK=on without a search MCP just means
// Generate runs without facts, same as it does with the flag off).
func newDocFactSearcher(servers []agent.MCPServer) *docFactSearcher {
	for _, server := range servers {
		if !strings.EqualFold(strings.TrimSpace(server.Name), "search") || server.Client == nil {
			continue
		}
		for _, tool := range server.Tools {
			if tool.Name == "web_search" {
				return &docFactSearcher{client: server.Client, input: parseWebSearchInput(tool.InputSchema)}
			}
		}
	}
	return nil
}

// maxFactsRunes keeps a web_search result from blowing up every plan/fill
// prompt that follows it.
const maxFactsRunes = 4000

// Facts returns web_search's raw text for topic+details, or "" on any
// failure (unsupported schema, network error, nil receiver) — fact-check
// degrading silently to "no facts" matches задача 30b's own fallback rule
// ("нет факт-чека — пиши общими словами", already the model's instruction
// regardless of facts being present).
func (s *docFactSearcher) Facts(ctx context.Context, topic, details string) string {
	if s == nil {
		return ""
	}
	query := strings.TrimSpace(topic)
	if details != "" {
		query += ". " + details
	}
	args, err := factSearchArguments(s.input, query)
	if err != nil {
		return ""
	}
	raw, err := s.client.CallTool(ctx, "web_search", args)
	if err != nil {
		return ""
	}
	if r := []rune(raw); len(r) > maxFactsRunes {
		raw = string(r[:maxFactsRunes])
	}
	return raw
}

func factSearchArguments(input webSearchInput, query string) (json.RawMessage, error) {
	if input.err != nil {
		return nil, input.err
	}
	values := map[string]any{
		"objective":      "найти проверяемые факты (даты, цифры, события, имена) по теме для документа",
		"search_queries": []string{query},
	}
	args := make(map[string]any, len(values))
	for name := range input.required {
		v, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("web_search requires unsupported input %q", name)
		}
		args[name] = v
	}
	for name, v := range values {
		if !input.accepts(name) {
			return nil, fmt.Errorf("web_search input schema does not accept %q", name)
		}
		args[name] = v
	}
	return json.Marshal(args)
}
