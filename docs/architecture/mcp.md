# Пакет / раздел: mcp

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/mcp` — минимальный клиент Model Context Protocol поверх
  Streamable HTTP (JSON-RPC 2.0): Initialize → notifications/initialized →
  ListTools → CallTool. Ответ сервера может прийти и как обычный JSON, и как
  одно SSE-событие (text/event-stream) — клиент понимает оба варианта;
  Mcp-Session-Id из ответа запоминается и уходит в следующие запросы.
  `Connect(ctx, name, url, token)` — хендшейк + список инструментов одним вызовом.
  `CallTool` передаёт отсутствующие и JSON null аргументы как пустой объект `{}`.
  При HTTP 404 для существующей сессии клиент лениво выполняет новый handshake
  без старого идентификатора и повторяет запрос один раз; одновременные вызовы
  используют общее переподключение. Другие ошибки не повторяются.
- Browserbase — специальный сервер `browser`: при `ZIZ_BROWSERBASE=on` он
  подключается отдельно к `https://mcp.browserbase.com/mcp` с
  `ZIZ_MCP_BROWSER_API_KEY`. Его `act`/`navigate` намеренно не попадают в
  общий `agent.mcpTools`: они доступны только через `internal/browserbase`,
  который проверяет домены, robots.txt/ToS, чувствительные экраны и
  server-owned подтверждение финальной отправки.
