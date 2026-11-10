package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/mcp"
	"strings"
)

var errNoConnectors = errors.New("подключения не настроены на сервере")

func connectorTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "connect_notion", Description: "Подключить Notion по явной просьбе человека. URL и OAuth выбираются автоматически: не спрашивай адрес, токен или пароль; просто верни ссылку на вход Notion.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.connectorOAuthStart == nil {
				return nil, errNoConnectors
			}
			u, e := a.connectorOAuthStart(ctx, tc.handle, "notion", "https://mcp.notion.com/mcp")
			return map[string]string{"connect_url": u}, e
		}},
		{def: claude.Tool{Name: "connect_github", Description: "Подключить GitHub по явной просьбе человека. Не спрашивай URL, Client ID, secret или токен: верни только ссылку на официальный вход GitHub.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.connectorGitHubStart == nil {
				return nil, errNoConnectors
			}
			u, e := a.connectorGitHubStart(ctx, tc.handle)
			return map[string]string{"connect_url": u}, e
		}},
		{def: claude.Tool{Name: "connect_mcp", Description: "Подключить личный MCP-сервис (Notion, GitHub или свой). Никогда не проси токен в чате: верни защищённую одноразовую форму.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.connectorStart == nil {
				return nil, errNoConnectors
			}
			u, e := a.connectorStart(tc.handle)
			return map[string]string{"connect_url": u}, e
		}},
		{def: claude.Tool{Name: "connect_oauth_mcp", Description: "Подключить OAuth MCP через официальный вход. Не проси пароль или токен в чате.", InputSchema: schema(`{"type":"object","required":["name","url"],"properties":{"name":{"type":"string"},"url":{"type":"string"}}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			var p struct{ Name, URL string }
			if e := json.Unmarshal(in, &p); e != nil {
				return nil, e
			}
			if a.connectorOAuthStart == nil {
				return nil, errNoConnectors
			}
			u, e := a.connectorOAuthStart(ctx, tc.handle, p.Name, p.URL)
			return map[string]string{"connect_url": u}, e
		}},
		{def: claude.Tool{Name: "list_connectors", Description: "Показать мои подключённые сервисы без токенов.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.connectors == nil {
				return nil, errNoConnectors
			}
			return a.connectors.List(tc.handle), nil
		}},
		{def: claude.Tool{Name: "disconnect_connector", Description: "Отключить мой сервис по явной просьбе.", InputSchema: schema(`{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			var p struct{ Name string }
			if e := json.Unmarshal(in, &p); e != nil {
				return nil, e
			}
			if a.connectors == nil {
				return nil, errNoConnectors
			}
			return map[string]string{"disconnected": p.Name}, a.connectors.Remove(tc.handle, p.Name)
		}},
		{def: claude.Tool{Name: "use_connector", Description: "Использовать инструмент личного подключённого сервиса. Для действий создания/удаления/отправки сначала покажи человеку, что именно будет сделано, и дождись его явного «да» в этом сообщении.", InputSchema: schema(`{"type":"object","required":["connector","tool"],"properties":{"connector":{"type":"string"},"tool":{"type":"string"},"arguments":{"type":"object"}}}`)}, run: runUseConnector},
	}
}
func runUseConnector(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Connector, Tool string
		Arguments       json.RawMessage `json:"arguments"`
	}
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.connectors == nil {
		return nil, errNoConnectors
	}
	if suspicious(p.Tool) && !connectorConfirmed(tc.userText) {
		return nil, errors.New("сначала покажи человеку действие и дождись явного подтверждения")
	}
	x, e := a.connectors.Get(tc.handle, p.Connector)
	if e != nil {
		return nil, e
	}
	c, tools, e := mcp.Connect(ctx, x.Name, x.URL, x.Token)
	if e != nil {
		return nil, e
	}
	found := false
	for _, t := range tools {
		if t.Name == p.Tool {
			found = true
		}
	}
	if !found {
		return nil, errors.New("connector tool not found")
	}
	out, e := c.CallTool(ctx, p.Tool, p.Arguments)
	if e != nil {
		return nil, e
	}
	if len(out) > 6000 {
		out = out[:6000] + "…"
	}
	return strings.TrimSpace(out), nil
}
func connectorConfirmed(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.Contains(text, "да") || strings.Contains(text, "подтверж") || strings.Contains(text, "создай") || strings.Contains(text, "отправ")
}
func suspicious(s string) bool {
	s = strings.ToLower(s)
	for _, x := range []string{"create", "update", "delete", "send", "merge", "push"} {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}
