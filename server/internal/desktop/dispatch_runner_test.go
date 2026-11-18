package desktop

import (
	"context"
	"strings"
	"testing"
)

func TestDispatchRunnerRunsAgentDesktopForUpdatedClient(t *testing.T) {
	agentDesktop := runnerFunc(func(context.Context, string, Hands, Info) (string, error) { return "agent-desktop", nil })
	d := &DispatchRunner{AgentDesktop: agentDesktop}

	got, err := d.Run(context.Background(), "x", nil, Info{AgentDesktop: true})
	if err != nil || got != "agent-desktop" {
		t.Fatalf("updated client: got %q, %v, want agent-desktop", got, err)
	}
}

func TestDispatchRunnerRefusesClientWithoutAgentDesktop(t *testing.T) {
	ran := false
	agentDesktop := runnerFunc(func(context.Context, string, Hands, Info) (string, error) {
		ran = true
		return "", nil
	})
	d := &DispatchRunner{AgentDesktop: agentDesktop}

	for _, tt := range []struct{ os, want string }{
		{"mac", "Mac"},
		{"windows", "Windows"},
		{"", "обновите"},
	} {
		got, err := d.Run(context.Background(), "x", nil, Info{OS: tt.os, AgentDesktop: false})
		if err != nil {
			t.Fatalf("os=%q: err %v", tt.os, err)
		}
		if !strings.Contains(strings.ToLower(got), strings.ToLower(tt.want)) {
			t.Fatalf("os=%q: message %q doesn't mention %q", tt.os, got, tt.want)
		}
	}
	if ran {
		t.Fatal("must never run agent-desktop for a client that never reported a version")
	}
}
