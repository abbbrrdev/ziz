package desktop

import (
	"context"
	"testing"
)

func TestDispatchRunnerPicksLegacyForOldClient(t *testing.T) {
	legacy := runnerFunc(func(context.Context, string, Hands, Info) (string, error) { return "legacy", nil })
	agentDesktop := runnerFunc(func(context.Context, string, Hands, Info) (string, error) { return "agent-desktop", nil })
	d := &DispatchRunner{Legacy: legacy, AgentDesktop: agentDesktop, Engine: "agent-desktop"}

	got, err := d.Run(context.Background(), "x", nil, Info{AgentDesktop: false})
	if err != nil || got != "legacy" {
		t.Fatalf("old client without agent-desktop: got %q, %v, want legacy", got, err)
	}
	got, err = d.Run(context.Background(), "x", nil, Info{AgentDesktop: true})
	if err != nil || got != "agent-desktop" {
		t.Fatalf("updated client: got %q, %v, want agent-desktop", got, err)
	}
}

func TestDispatchRunnerEngineLegacyForcesOldEngineEvenForUpdatedClient(t *testing.T) {
	legacy := runnerFunc(func(context.Context, string, Hands, Info) (string, error) { return "legacy", nil })
	agentDesktop := runnerFunc(func(context.Context, string, Hands, Info) (string, error) { return "agent-desktop", nil })
	d := &DispatchRunner{Legacy: legacy, AgentDesktop: agentDesktop, Engine: "legacy"}

	got, err := d.Run(context.Background(), "x", nil, Info{AgentDesktop: true})
	if err != nil || got != "legacy" {
		t.Fatalf("ZIZ_DESKTOP_ENGINE=legacy: got %q, %v, want legacy even for an updated client", got, err)
	}
}
