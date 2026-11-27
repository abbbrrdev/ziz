package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/mcp"
	"strings"
	"time"
)

var errNoConnectors = errors.New("[internal note — do not quote, reply in the user's language] connections not set up on the server")

func connectorTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "connect_notion", Description: "Подключить Notion по явной просьбе человека. URL и OAuth выбираются автоматически: не спрашивай адрес, токен или пароль; просто верни ссылку на вход Notion.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.connectorOAuthStart == nil {
				return nil, errNoConnectors
			}
			u, e := a.connectorOAuthStart(ctx, tc.handle, "notion", "https://mcp.notion.com/mcp")
			return map[string]string{"connect_url": u}, e
		}},
		{def: claude.Tool{Name: "connect_github", Description: "Подключить GitHub по явной просьбе человека. GitHub попросит scope repo (включая приватные репозитории) и read:org, чтобы видеть репозитории организации; действия записи всё равно требуют отдельного подтверждения в чате. Не спрашивай URL, Client ID, secret или токен: верни только ссылку на официальный вход GitHub.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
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
		{def: claude.Tool{Name: "disconnect_connector", Description: "Отключить мой сервис по явной просьбе.", InputSchema: schema(`{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}`)}, run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			var p struct{ Name string }
			if e := json.Unmarshal(in, &p); e != nil {
				return nil, e
			}
			if a.connectors == nil {
				return nil, errNoConnectors
			}
			if a.connectorDisconnect == nil {
				return nil, errors.New("отключение сервиса временно недоступно")
			}
			if err := a.connectorDisconnect(ctx, tc.handle, p.Name); err != nil {
				return nil, err
			}
			return map[string]string{"disconnected": p.Name}, nil
		}},
		{def: claude.Tool{Name: "use_connector", Description: "Использовать инструмент личного подключённого сервиса. Если инструмент не помечен сервером как read-only, сначала покажи человеку название и аргументы действия. В следующем сообщении дождись его явного «да», затем повтори ТОЧНО тот же вызов.", InputSchema: schema(`{"type":"object","required":["connector","tool"],"properties":{"connector":{"type":"string"},"tool":{"type":"string"},"arguments":{"type":"object"}}}`)}, run: runUseConnector},
	}
}

const connectorConfirmationTTL = 15 * time.Minute
const connectorCacheTTL = 10 * time.Minute

type connectorClient interface {
	CallTool(context.Context, string, json.RawMessage) (string, error)
}

type connectorOpener func(context.Context, connector.Connector) (connectorClient, []mcp.Tool, error)

type pendingConnectorAction struct {
	hash      [sha256.Size]byte
	expiresAt time.Time
}

type cachedConnectorSession struct {
	client    connectorClient
	tools     []mcp.Tool
	expiresAt time.Time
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
	x, e := a.connectors.Get(tc.handle, p.Connector)
	if e != nil {
		return nil, e
	}
	if x.Auth == "oauth" && a.connectorRefresh != nil {
		x, e = a.connectorRefresh(ctx, x, false)
		if e != nil {
			return nil, e
		}
	}
	cacheKey := connectorSessionKey(x)
	c, tools, e := a.connectorSession(ctx, x, cacheKey)
	if e != nil && x.Auth == "oauth" && connectorUnauthorized(e) && a.connectorRefresh != nil {
		a.forgetConnectorSession(cacheKey)
		x, e = a.connectorRefresh(ctx, x, true)
		if e == nil {
			cacheKey = connectorSessionKey(x)
			c, tools, e = a.connectorSession(ctx, x, cacheKey)
		}
	}
	if e != nil {
		return nil, e
	}
	var selected *mcp.Tool
	for _, t := range tools {
		if t.Name == p.Tool {
			selected = &t
			break
		}
	}
	if selected == nil {
		return nil, errors.New("connector tool not found")
	}
	args, e := canonicalConnectorArgs(p.Arguments)
	if e != nil {
		return nil, e
	}
	if !connectorToolReadOnly(*selected) {
		if tc.automation {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] automation cannot perform this action; suggest it to the person")
		}
		hash := connectorActionHash(tc.handle, p.Connector, p.Tool, args)
		if !a.consumeConnectorConfirmation(tc.handle, hash, tc.userText) {
			a.rememberConnectorConfirmation(tc.handle, hash)
			return map[string]any{
				"confirmation_required": true,
				"connector":             p.Connector,
				"tool":                  p.Tool,
				"arguments":             json.RawMessage(args),
				"note":                  "[internal note — do not quote, reply in the user's language] Show the person this action and wait for an explicit 'yes' in the next message. Then repeat without changes in connector, tool and arguments.",
			}, nil
		}
	}
	out, e := c.CallTool(ctx, p.Tool, args)
	if e != nil && x.Auth == "oauth" && connectorUnauthorized(e) && a.connectorRefresh != nil {
		a.forgetConnectorSession(cacheKey)
		x, e = a.connectorRefresh(ctx, x, true)
		if e == nil {
			cacheKey = connectorSessionKey(x)
			c, _, e = a.connectorSession(ctx, x, cacheKey)
			if e == nil {
				out, e = c.CallTool(ctx, p.Tool, args)
			}
		}
	}
	if e != nil {
		a.forgetConnectorSession(cacheKey)
		return nil, e
	}
	if len(out) > 6000 {
		out = out[:6000] + "…"
	}
	return strings.TrimSpace(out), nil
}

func connectorSessionKey(x connector.Connector) string {
	hash := sha256.Sum256([]byte(x.Owner + "\x00" + x.Name + "\x00" + x.URL + "\x00" + x.Token + "\x00" + x.Added.UTC().Format(time.RFC3339Nano)))
	return string(hash[:])
}

func (a *Agent) connectorSession(ctx context.Context, x connector.Connector, key string) (connectorClient, []mcp.Tool, error) {
	a.connectorCacheMu.Lock()
	if cached, ok := a.connectorCache[key]; ok && a.now().Before(cached.expiresAt) {
		a.connectorCacheMu.Unlock()
		return cached.client, cached.tools, nil
	}
	a.connectorCacheMu.Unlock()

	client, tools, err := a.openConnector(ctx, x)
	if err != nil {
		return nil, nil, err
	}
	a.connectorCacheMu.Lock()
	if a.connectorCache == nil {
		a.connectorCache = map[string]cachedConnectorSession{}
	}
	a.connectorCache[key] = cachedConnectorSession{client: client, tools: tools, expiresAt: a.now().Add(connectorCacheTTL)}
	a.connectorCacheMu.Unlock()
	return client, tools, nil
}

func (a *Agent) forgetConnectorSession(key string) {
	a.connectorCacheMu.Lock()
	delete(a.connectorCache, key)
	a.connectorCacheMu.Unlock()
}

func connectorUnauthorized(err error) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP 401")
}

func (a *Agent) openConnector(ctx context.Context, x connector.Connector) (connectorClient, []mcp.Tool, error) {
	if a.connectorOpen != nil {
		return a.connectorOpen(ctx, x)
	}
	return mcp.Connect(ctx, x.Name, x.URL, x.Token)
}

func connectorToolReadOnly(t mcp.Tool) bool {
	if t.Annotations != nil {
		return t.Annotations.ReadOnlyHint
	}
	name := strings.ToLower(t.Name)
	for _, prefix := range []string{"get_", "list_", "search_", "read_", "fetch_", "query_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func canonicalConnectorArgs(raw json.RawMessage) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return json.RawMessage(`{}`), nil
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("connector arguments: %w", err)
	}
	if args == nil {
		return nil, errors.New("connector arguments must be an object")
	}
	out, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func connectorActionHash(owner, connectorName, tool string, args json.RawMessage) [sha256.Size]byte {
	return sha256.Sum256([]byte(owner + "\x00" + connectorName + "\x00" + tool + "\x00" + string(args)))
}

func (a *Agent) rememberConnectorConfirmation(owner string, hash [sha256.Size]byte) {
	a.connectorPendingMu.Lock()
	defer a.connectorPendingMu.Unlock()
	if a.connectorPending == nil {
		a.connectorPending = map[string]pendingConnectorAction{}
	}
	a.connectorPending[owner] = pendingConnectorAction{hash: hash, expiresAt: a.now().Add(connectorConfirmationTTL)}
}

func (a *Agent) consumeConnectorConfirmation(owner string, hash [sha256.Size]byte, text string) bool {
	a.connectorPendingMu.Lock()
	defer a.connectorPendingMu.Unlock()
	pending, ok := a.connectorPending[owner]
	if !ok || !a.now().Before(pending.expiresAt) || pending.hash != hash || !explicitYes(text) {
		return false
	}
	delete(a.connectorPending, owner)
	return true
}
