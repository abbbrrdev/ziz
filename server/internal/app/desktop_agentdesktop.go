package app

import (
	"log/slog"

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
// "what it thinks and does" line.
func newDesktopRunner(cfg *config.Config, meter *usage.Recorder, log *slog.Logger) *desktop.DispatchRunner {
	agentDesktop := desktop.NewAgentDesktopRunner(buildComputerModel(cfg, meter), cfg.ComputerModel)
	agentDesktop.SnapshotMaxNodes = cfg.DesktopSnapshotMaxNodes
	agentDesktop.Log = log
	return &desktop.DispatchRunner{AgentDesktop: agentDesktop}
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
