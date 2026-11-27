package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mcp"
)

// connectBrowserMCP connects Browserbase separately from connectMCPServers:
// publishing its powerful act tool through generic mcpTools would bypass the
// confirmation, payment and prompt-injection policy in internal/browserbase.
func connectBrowserMCP(cfg *config.Config, log *slog.Logger) *mcp.Client {
	if !cfg.Browserbase {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, tools, err := mcp.Connect(ctx, "browser", cfg.BrowserMCP.URL, cfg.BrowserMCP.Token)
	if err != nil {
		log.Warn("browserbase: MCP unavailable, browser disabled", "err", err)
		return nil
	}
	required := map[string]bool{"start": false, "end": false, "navigate": false, "act": false, "extract": false}
	for _, tool := range tools {
		if _, ok := required[strings.ToLower(tool.Name)]; ok {
			required[strings.ToLower(tool.Name)] = true
		}
	}
	for name, present := range required {
		if !present {
			log.Warn("browserbase: MCP missing required tool, browser disabled", "tool", name)
			return nil
		}
	}
	log.Info("browserbase: MCP connected", "tools", len(tools))
	return client
}

func (a *app) startBrowserbase(r router, rm *richManager) {
	if !a.cfg.Browserbase {
		return
	}
	if a.browserMCP == nil || rm == nil {
		a.log.Warn("browserbase disabled", "reason", "MCP connection or confirmation buttons unavailable")
		return
	}
	m, err := browserbase.Open(browserbase.Options{
		SecretKey: a.cfg.SecretKey,
		Client: a.browserMCP, DataDir: a.cfg.DataDir, MaxSteps: a.cfg.BrowserMaxSteps,
		DailySessions: a.cfg.BrowserDailySessions, DenyDomains: a.cfg.BrowserDenyDomains,
		OutreachMode: a.cfg.Outreach, Usage: a.usage,
		// AskConfirmation shows the exact prepared action (docs/security-audit
		// -2026-11.md #9) through the common pending-action mechanism
		// (confirm.go), same as any other gated tool — resuming only ever
		// happens via Agent.RunConfirmedTool after a verified Да, never by
		// the model deciding to call web_task(confirmed:true) itself.
		// instruction/site in the replayed args are placeholders: Manager.
		// StartAt ignores both once it finds this exact owner+taskID still
		// pending and resumes from its own remembered summary instead.
		AskConfirmation: func(ctx context.Context, owner, taskID, summary string) error {
			lang := a.userLang(owner)
			if err := r.Send(ctx, owner, i18n.T(lang, "browserbase.ready_to_send", summary)); err != nil {
				return err
			}
			if a.confirm == nil {
				return errors.New("confirmation isn't set up")
			}
			args, err := json.Marshal(map[string]any{"instruction": "продолжить", "task_id": taskID, "confirmed": true})
			if err != nil {
				return err
			}
			return a.confirm.Propose(ctx, owner, nil, "web_task", i18n.T(lang, "browserbase.send_this"), taskID, args)
		},
	})
	if err != nil {
		a.log.Warn("browserbase disabled", "err", err)
		return
	}
	m.OnDone = func(o browserbase.Outcome) {
		if o.AwaitingConfirm {
			return // AskConfirmation already sent the exact summary and the card.
		}
		text := strings.TrimSpace(o.Text)
		if o.Err != nil {
			text = "Задача остановилась: " + o.Err.Error()
		}
		if text == "" {
			text = "Работа в облачном браузере завершена."
		}
		if o.HandoffURL != "" {
			text += "\nПродолжи сам на сайте: " + o.HandoffURL
		}
		if err := r.Send(context.Background(), o.Owner, text); err != nil && !errors.Is(err, context.Canceled) {
			a.log.Warn("browserbase result send", "err", err)
		}
	}
	a.agent.SetBrowser(m)
	a.browserForget = m.ForgetOwner
	a.log.Info("browserbase enabled", "max_steps", a.cfg.BrowserMaxSteps, "daily_sessions", a.cfg.BrowserDailySessions)
}
