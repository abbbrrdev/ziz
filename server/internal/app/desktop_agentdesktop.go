package app

import (
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/usage"
)

// newDesktopRunner builds задача 44's DispatchRunner: the legacy
// screenshot/`computer`-tool OpenAIRunner always available as a fallback,
// plus the new agent-desktop-driven runner on an ordinary tool-calling
// model (ZIZ_COMPUTER_MODEL) — picked per device by DispatchRunner itself,
// based on whether that device's client reported an agent-desktop version.
func newDesktopRunner(cfg *config.Config, meter *usage.Recorder) *desktop.DispatchRunner {
	legacy := desktop.NewOpenAIRunner(cfg.OpenAIKey, cfg.ComputerModel)
	agentDesktop := desktop.NewAgentDesktopRunner(buildComputerModel(cfg, meter), cfg.ComputerModel)
	agentDesktop.SnapshotMaxNodes = cfg.DesktopSnapshotMaxNodes
	return &desktop.DispatchRunner{Legacy: legacy, AgentDesktop: agentDesktop, Engine: cfg.DesktopEngine}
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
