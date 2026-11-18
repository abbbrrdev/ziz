package app

import (
	"context"
	"log/slog"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/usage"
)

// newDesktopRunner builds задача 45's single desktop engine: agent-desktop
// (github.com/vercel-labs/agent-desktop) on an ordinary tool-calling model
// (ZIZ_COMPUTER_MODEL), wrapped in desktop.DispatchRunner so a computer that
// never reported an agent-desktop version gets a friendly refusal instead of
// the old screenshot-based engine, which задача 45 removed without a fallback.
// log (задача 46) gives AgentDesktopRunner somewhere to write its per-step
// "what it thinks and does" line. ag (задача "desktop ux round 3" п.1) is
// the ordinary chat agent, reused to prepare real content before the
// executor ever touches the screen — nil only in tests that don't need it.
func newDesktopRunner(cfg *config.Config, meter *usage.Recorder, log *slog.Logger, ag *agent.Agent) *desktop.DispatchRunner {
	agentDesktop := desktop.NewAgentDesktopRunner(buildComputerModel(cfg, meter), cfg.ComputerModel)
	agentDesktop.SnapshotMaxNodes = cfg.DesktopSnapshotMaxNodes
	agentDesktop.Log = log
	if ag != nil {
		agentDesktop.ContentPrep = &desktopContentPreparer{agent: ag}
	}
	return &desktop.DispatchRunner{AgentDesktop: agentDesktop}
}

// desktopContentPreparer (задача "desktop ux round 3/4" п.1/2) answers a
// content request through the ordinary Ziz agent — weather, rates, web
// search, documents, whatever a chat message can reach — instead of the
// desktop executor inventing facts or browsing the web itself for them. A
// live test found the executor going to a weather site on its own even
// with prompt-only guidance; this makes content-prep a real code path
// instead of something the model has to remember to do.
//
// It runs through Agent.IsolatedAnswer, not Handle: a content request is a
// service call, not something the person typed, and must never show up in
// their real chat history/memory. info.Owner == "" (an unlinked device)
// just means no personal tools are offered — weather/rates/search need no
// identity, so content-prep works for a standalone computer too.
type desktopContentPreparer struct {
	agent *agent.Agent
}

func (p *desktopContentPreparer) Prepare(ctx context.Context, info desktop.Info, request string) (desktop.ContentResult, error) {
	var tools []string
	text, err := p.agent.IsolatedAnswer(agent.WithToolLog(ctx, &tools), info.Owner, request)
	if err != nil {
		return desktop.ContentResult{Tools: tools}, err
	}
	return desktop.ContentResult{Text: text, Tools: tools}, nil
}

// buildComputerModel mirrors docs_generate.go's buildCloudModel (same
// APIKey/Provider as the main chat model, just ZIZ_COMPUTER_MODEL instead
// of ZIZ_MODEL) — задача 44 п.3 wants an ordinary text-and-tools model,
// not the OpenAI `computer` tool, so it can be either configured provider.
func buildComputerModel(cfg *config.Config, meter *usage.Recorder) desktop.LLM {
	if cfg.Provider == config.ProviderOpenAI {
		return usage.WrapModel(openai.New(cfg.APIKey, cfg.ComputerModel, cfg.Reasoning), meter, "openai", cfg.ComputerModel)
	}
	return usage.WrapModel(claude.New(cfg.APIKey, cfg.ComputerModel), meter, "anthropic", cfg.ComputerModel)
}
