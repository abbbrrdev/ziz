package app

import (
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/openai"
	llmrouter "github.com/rauan/ziz/internal/router"
	"github.com/rauan/ziz/internal/usage"
)

func newLLM(cfg *config.Config, meter *usage.Recorder) agent.LLM {
	cloud := cloudLLM(cfg, meter)
	if cfg.Router == llmrouter.ModeCloud {
		return cloud
	}
	lc := local.New(cfg.LocalURL, cfg.LocalModel)
	lc.APIKey, lc.NoThink = cfg.LocalKey, cfg.LocalNoThink
	return &llmrouter.Router{
		Local: usage.WrapModel(lc, meter, "local", cfg.LocalModel), Cloud: cloud, Mode: cfg.Router, Timeout: cfg.LocalTimeout,
		MaxLocalStep: cfg.LocalMaxSteps, MaxInput: cfg.LocalMaxInput, Log: newLogger(),
	}
}

// cloudLLM is the big model: OpenAI or Anthropic.
func cloudLLM(cfg *config.Config, meters ...*usage.Recorder) agent.LLM {
	var meter *usage.Recorder
	if len(meters) > 0 {
		meter = meters[0]
	}
	if cfg.Provider == config.ProviderOpenAI {
		return usage.WrapModel(openai.New(cfg.APIKey, cfg.Model, cfg.Reasoning), meter, "openai", cfg.Model)
	}
	return usage.WrapModel(claude.New(cfg.APIKey, cfg.Model), meter, "anthropic", cfg.Model)
}

// cloudPhotoLLM deliberately bypasses the local-model router: photos need a
// vision-capable cloud model and must not be flattened into local text.
func cloudPhotoLLM(cfg *config.Config, meters ...*usage.Recorder) agent.LLM {
	var meter *usage.Recorder
	if len(meters) > 0 {
		meter = meters[0]
	}
	if cfg.Provider == config.ProviderOpenAI {
		return usage.WrapModel(openai.New(cfg.APIKey, cfg.PhotoModel, cfg.Reasoning), meter, "openai", cfg.PhotoModel)
	}
	return usage.WrapModel(claude.New(cfg.APIKey, cfg.PhotoModel), meter, "anthropic", cfg.PhotoModel)
}
