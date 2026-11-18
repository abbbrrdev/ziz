package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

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

// desktopContentPreparer (задача "desktop ux round 3" п.1б) answers a
// content request through the ordinary Ziz agent — weather, rates, web
// search, documents, whatever a chat message can reach — instead of the
// desktop executor inventing facts or browsing the web itself for them. A
// live test found the executor going to a weather site on its own even
// with prompt-only guidance; this makes content-prep a real code path
// instead of something the model has to remember to do.
type desktopContentPreparer struct {
	agent *agent.Agent
}

func (p *desktopContentPreparer) Prepare(ctx context.Context, info desktop.Info, request string) (desktop.ContentResult, error) {
	if info.Owner == "" {
		return desktop.ContentResult{}, errors.New("компьютер не привязан ни к одному человеку — не могу подготовить текст его инструментами")
	}
	note := fmt.Sprintf("[Готовлю текст для компьютера «%s»: его вставят в документ/поле как есть, без приветствий и пояснений — "+
		"используй свои инструменты (погода, курс, поиск) за фактами, не выдумывай числа и даты. Ответь только готовым текстом, без вступления "+
		"и без вопросов. Запрос: %s]", info.Name, request)
	var tools []string
	replies, err := p.agent.Handle(agent.WithToolLog(ctx, &tools), info.Owner, note)
	if err != nil {
		return desktop.ContentResult{Tools: tools}, err
	}
	return desktop.ContentResult{Text: strings.TrimSpace(strings.Join(replies, "\n\n")), Tools: tools}, nil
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
