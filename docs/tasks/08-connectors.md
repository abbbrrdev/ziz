# Задача 8: подключение сервисов — Notion, GitHub, свои MCP

Прочитай CLAUDE.md и docs/tasks/README.md (общие правила). Нужна задача 0. Изучи `internal/mcp`
(клиент Streamable HTTP уже есть) и как MCP-инструменты попадают к агенту (`mcpTools` в tools.go,
префикс `<server>__<tool>`). Сейчас MCP-серверы общие для всех (ZIZ_MCP_SERVERS); нужно — свои у каждого.

## Что должен уметь Ziz
- «Подключи Notion» / «подключи GitHub» → ссылка → вход → Ziz умеет «добавь в Notion заметку…»,
  «какие у меня открытые issues?».
- «Подключи свой MCP-сервер» → одноразовая форма (URL + токен, если нужен) → инструменты доступны
  только этому человеку.
- «Мои подключения», «отключи GitHub».

## Как сделать
1. `data/connectors.json`: Connector{Owner, Name, URL, Auth (none|bearer|oauth), токены зашифрованы,
   Tools кэш, Added}. Лимит 5 на человека.
2. OAuth для удалённых MCP по спецификации MCP Authorization: обнаружение
   (`/.well-known/oauth-protected-resource`, `/.well-known/oauth-authorization-server`), динамическая
   регистрация клиента (RFC 7591), authorization code + PKCE, refresh. Callback `/oauth/mcp/callback`.
   Пресеты: Notion (официальный удалённый MCP), GitHub (официальный удалённый MCP; если OAuth там
   недоступен для нашего клиента — personal access token через одноразовую форму, не через чат).
3. Свой сервер: одноразовая форма из задачи 0, проверка (initialize + tools/list), только https (кроме
   явно разрешённых в env хостов), защита от SSRF: запрет приватных/loopback адресов после резолва.
4. Агент: при Handle подмешивать инструменты подключений этого человека (префикс `<name>__`),
   кэш tools/list на 10 минут, ограничение на общее число инструментов (если много — только по
   ключевым словам запроса/по выбору модели через мета-инструмент `use_connector{name}`).
5. Подтверждение: инструменты, похожие на запись/удаление (по annotations MCP `destructiveHint`/
   `readOnlyHint`, иначе по имени: create/update/delete/send/merge/push), — только после «да».
6. Ответы MCP обрезать (~6000 символов), ошибки — понятным текстом.
7. Тесты: фейковый MCP-сервер с OAuth (discovery, DCR, PKCE, refresh), изоляция между пользователями,
   SSRF-проверки, подтверждение деструктивных вызовов.

## Готово, когда
Подключил свой Notion и GitHub, Ziz создал страницу в Notion и показал мои issues; у другого пользователя
этих инструментов нет.
