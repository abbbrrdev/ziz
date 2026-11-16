package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/mcp"
)

// connectMCPServers connects to every configured MCP server and lists its
// tools. A server that's unreachable is logged and skipped — Ziz runs fine
// without it. Split out of main.go to keep that file under the 500-line
// limit (internal/lint).
func connectMCPServers(servers []config.MCPServer, log *slog.Logger) []agent.MCPServer {
	var out []agent.MCPServer
	for _, s := range servers {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cli, tools, err := mcp.Connect(ctx, s.Name, s.URL, s.Token)
		cancel()
		if err != nil {
			log.Warn("mcp: server unavailable, continuing without it", "server", s.Name, "url", s.URL, "err", err)
			continue
		}
		log.Info("mcp: connected", "server", s.Name, "tools", len(tools))
		out = append(out, agent.MCPServer{Name: s.Name, Client: cli, Tools: tools})
	}
	return out
}
