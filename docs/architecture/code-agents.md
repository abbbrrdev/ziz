# Пакет / раздел: codeagent

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

Задача 28: «подключи codex» → «что строим?» → «перепиши X» → Ziz ставит задачу и следит за результатом.
Пользователь выбирает агента (codex/claude/cursor); Ziz не пишет код и никогда не мержит сам.

## Шаг 0 — что умеет безголовый режим у каждого агента (проверено 2026-11, официальные источники)

- **OpenAI Codex** — облако: упоминание `@codex` в комментарии к issue/PR своим GitHub-ботом
  запускает код-ревью (`@codex review`) либо обычную задачу (`@codex` + текст) с этим issue/PR
  как контекстом; подключается в настройках Codex Cloud (chatgpt.com/codex → GitHub). По отзывам
  разработчиков на момент проверки нестабильно (несколько открытых issues про зависшие/проваленные
  запуски не-review упоминаний, окт–нояб 2026) — честно предупреждаем об этом в подсказке, если
  агент долго не реагирует. CLI: `codex exec` (`codex e`), безголовый — `--sandbox read-only|
  workspace-write`, `--full-auto`, `--json`, `-o/--output-last-message`, `--ephemeral`. Отдельный
  официальный GitHub Action (`codex exec` в CI) — только по событиям workflow, не по упоминаниям.
  Источники: [learn.chatgpt.com/docs/third-party/github](https://learn.chatgpt.com/docs/third-party/github),
  [learn.chatgpt.com/docs/cloud](https://learn.chatgpt.com/docs/cloud),
  [learn.chatgpt.com/docs/github-action](https://learn.chatgpt.com/docs/github-action),
  [developers.openai.com/codex/cli/reference](https://developers.openai.com/codex/cli/reference).
- **Claude Code** — GitHub Action (`anthropics/claude-code-action`): упоминание `@claude` в
  issue/PR-комментарии, ревью или в теле/заголовке нового issue запускает Claude; нужен
  установленный GitHub App «Claude» (github.com/apps/claude) и секрет `ANTHROPIC_API_KEY` или
  `CLAUDE_CODE_OAUTH_TOKEN` в репозитории + workflow-файл (`/install-github-app` или ручная
  установка). По умолчанию Claude коммитит в новую ветку и даёт ссылку на создание PR, а не
  открывает PR сам (настраивается). Только у кого есть write-доступ к репозиторию, может
  вызвать — это и используется как единственная «проверка доступа», которую Ziz не дублирует.
  CLI: `claude -p` (headless print mode), `--permission-mode acceptEdits|bypassPermissions`,
  `--max-turns`, `--allowedTools`. Источник: [code.claude.com/docs/en/github-actions](https://code.claude.com/docs/en/github-actions).
- **Cursor** — упоминание `@cursor` в комментарии к GitHub issue/PR запускает Cloud Agent
  (бывш. Background Agent); нужен подключённый в Cursor GitHub-интеграции (Settings →
  Integrations → Connect GitHub) репозиторий. Отдельно есть Cloud Agents REST API (v1, beta):
  `POST /v1/agents` (prompt + repos + model), статус `GET /v1/agents/{id}/runs/{runId}`
  (CREATING→RUNNING→FINISHED/ERROR/CANCELLED), SSE-стрим; лимиты API — 500 репозиториев на
  агента, 5 изображений в prompt. Cloud Agents входят в план от Premium ($30/мес), у API нужен
  ключ с настроенным on-demand billing. Ziz использует только GitHub-упоминание, не этот API
  (не нужен отдельный ключ Cursor). CLI headless: `cursor-agent -p --force` (print mode,
  `--force`/`--yolo` — без интерактивных подтверждений). Источники:
  [cursor.com/docs/integrations/github](https://cursor.com/docs/integrations/github),
  [cursor.com/docs/background-agent/api/overview](https://cursor.com/docs/background-agent/api/overview),
  [cursor.com/docs/cli/headless](https://cursor.com/docs/cli/headless).
- **Windsurf/Devin** — Cognition переименовала Windsurf в «Devin Desktop» в июне 2026; у Devin
  официальный REST API сессий (`POST /v3/organizations/{org}/sessions`, Bearer по ключу
  организации) и CLI (`cli.devin.ai`, автономные задачи из терминала; также умеет быть
  ACP-сервером по stdio для IDE). Официального GitHub-упоминания (`@devin` в issue/PR), как у
  трёх агентов выше, в проверенной документации не найдено — **не поддерживается** в Ziz:
  обходить интерфейс (эмулировать упоминание) не стали. Источники:
  [docs.devin.ai/api-reference/v3/sessions/post-organizations-sessions](https://docs.devin.ai/api-reference/v3/sessions/post-organizations-sessions),
  [cli.devin.ai](https://cli.devin.ai).

Итог архитектуры: все три поддерживаемых агента триггерятся одинаково — issue/комментарий с
`@agent` на GitHub. Поэтому «через GitHub» не нужен отдельный ключ API ни одного агента: только
GitHub-коннектор человека (`internal/connector`, задача 8). Ключи claude/codex (ANTHROPIC_API_KEY,
OPENAI_API_KEY) нужны только в desktop-режиме — там это CLI, уже настроенный человеком у себя
(Ziz их не хранит и не просит); cursor в desktop-режиме не используется совсем (см. ниже).

## internal/codeagent

- Два адаптера за интерфейсом `Runner{Start, Status, Cancel}`, оба пишут задачи в один
  `data/code_tasks.json` (`Store`, атомарная запись, как devices.json).
- **GitHubRunner** (`github.go`): `Start` создаёт issue (`POST /repos/{repo}/issues`) и сразу
  комментарий с упоминанием (`@codex`/`@claude`/`@cursor` + текст задачи) — так мирно работает
  и с Claude (мог бы сработать прямо из тела issue), и с Codex/Cursor (документированно нужен
  именно комментарий). Токен — GitHub OAuth человека из `internal/connector` (`connector.Get(
  owner, "github")`, тот же коннектор, что `connect_github`; scope `repo read:org` уже достаточен
  для REST API, отдельного ключа не нужно). `Status` ищет связанный PR через стандартный GitHub
  timeline (`cross-referenced`, как боковая панель «Development» на issue) — опрос с паузой
  (`Poll`, тикер раз в 2 минуты из `internal/app`), без вебхука. Если за `StaleAfter` (по
  умолчанию 15 мин) реакции нет — подсказка, где проверить подключение агента (install hint).
  `Cancel` закрывает issue (вежливый сигнал, не настоящая остановка — агент может уже работать).
- **DesktopRunner** (`desktop.go`): запускает CLI на компьютере человека через `internal/desktop`
  (задача 24/Mac-агент) — `Start` отказывает `cursor` сразу (`у cursor-agent -p --force нет
  песочницы`, только через GitHub), проверяет через `DeviceCheck` (в `internal/app`: только
  владелец устройства, папка из его же белого списка `Device.Repos`, компьютер онлайн), создаёт
  ветку `ziz/<agent>-<hex>` и дальше идёт в фоне: `Executor.Run` (на проде — `Hub.RunCode`,
  Job.Kind="exec" с Dir/Agent/Branch, таймаут по умолчанию 20 мин, не 90 с как у confirm).
  Результат — `git diff --stat` и `git remote get-url origin`, сохранённые как `StateReady`;
  **ничего не пушится**, пока `ConfirmPush` (`code_task_push`) не вызван явно после «да» в чате.
  Если устройство вернуло `Blocked` (см. ниже) — задача сразу `StateFailed` с причиной, `ConfirmPush`
  для неё невозможен. `ConfirmPush` сам отказывает, если `Branch` не начинается на `ziz/` (защита
  от испорченной записи — реальные ветки всегда такие), затем просит устройство `git push`
  (Job.Kind="push", там та же проверка префикса второй раз — `internal/app/codeagents.go` и
  Swift `CodeAgentRunner.push`), и открывает PR через `GitHubRunner.Token` + `codeagent.OpenPR`
  (тот же GitHub-коннектор, owner/repo — из распарсенного `git remote`); если GitHub не подключён
  или открыть PR через API не вышло — отдаёт обычную ссылку `.../compare/<branch>?expand=1`
  вместо ошибки. Отмена (`Cancel`) снимает контекст CLI-запуска на сервере, но не может убить
  процесс на компьютере (как и `computer_task` — это известное ограничение всей модели Job/poll).
- **Безопасность запуска на компьютере** (macOS-клиент, `CodeAgentRunner.exec` в `CodeAgent.swift`,
  сервер ничего из этого не видит — только что он прислал):
  - `claude -p` — `--permission-mode acceptEdits` + `--tools "Read,Edit,Write,Glob,Grep"`
    (убирает Bash/WebFetch/WebSearch целиком, а не просто требует подтверждения — см.
    code.claude.com/docs/en/cli-reference) + `--disallowedTools "mcp__*"` (на случай сетевых MCP
    в локальном конфиге Claude).
  - `codex exec` — `--sandbox workspace-write --full-auto` + явный `-c
    sandbox_workspace_write.network_access=false` (workspace-write по доке и так отключает сеть
    по умолчанию, но личный `~/.codex/config.toml` человека мог это переопределить).
  - `cursor-agent` в desktop-режиме не вызывается вообще (отказ выше, до диспетчеризации на
    устройство) — `-p --force` у него не имеет песочницы и выполняет любые shell-команды.
  - После запуска CLI и **до любых git-операций**: снимок всех локальных веток (имя→sha) до
    чекаута сравнивается со снимком после — если текущая ветка не та, что должна быть, или сдвинулась
    любая другая ветка, выполнение останавливается с ошибкой, ничего не коммитится и не пушится.
  - `git add -A` (уважает `.gitignore`), затем проверка застейженного: имена (`.env*`, `*.pem`,
    `*.key`, `id_rsa*`/`id_ed25519*`/`id_ecdsa*`, `*credentials*`, `*.p12`,
    `service-account*.json`), размер (> 5 МБ), содержимое маленьких текстовых файлов (`PRIVATE
    KEY`, `sk-`, `ghp_`, `AKIA`, `xox`). Нашлось — `git reset` (расстейдить, не коммитить),
    `JobResult{blocked:true, reasons:[...]}` без diff/remote (сервер узнаёт только причины, не
    содержимое). Не нашлось — `git commit -m <текст задачи>`, `git diff --cached --stat` как diff.
- Белый список папок — `Device.Repos` в `internal/desktop/registry.go` (`AllowRepo`, только
  владелец устройства, не helpers); `code_allow_folder` — единственный способ его пополнить.
- Одноразовое предупреждение о доступе — `Store.Warned/MarkWarned` (пара "owner\0device\0agent" в
  `code_tasks.json`): первый вызов `code_task` в desktop-режиме для новой пары компьютер+агент
  возвращает отдельное `confirmation_required` с текстом про доступ к папке, и только после «да»
  переходит к обычному подтверждению запуска (значит первый раз — два «да» подряд, дальше одно).
- Публичный репозиторий — `GitHubRunner.RepoPublic` (`GET /repos/{repo}`, тот же вызов, что и
  поиск default branch) проверяется при показе подтверждения `code_task` для GitHub-режима; если
  репозиторий публичный, в ответ добавляется `warning: "⚠️ Репозиторий публичный: текст задачи
  увидят все."` — без «да» issue не создаётся, как и для обычного подтверждения.
- Подтверждение перед запуском и перед push — тот же паттерн, что `use_connector`: sha256-хэш
  (handle+agent+repo/device/dir+текст) + `explicitYes` на следующее сообщение, 15 минут на ответ
  (`internal/agent/codeagent.go`, `pendingCodeTask`; одноразовое предупреждение о доступе —
  отдельный хэш "firstrun\0..." в том же пендинге, последовательно, не параллельно).
- macOS-клиент (`macos/Sources/Ziz/CodeAgent.swift`) — флаги CLI и проверки перед git-операциями
  расписаны выше («Безопасность запуска на компьютере»). Собирается и проверено `swift build`
  (не Xcode-сборка — её делает сам Рауан). **Windows-агент (`windows/`) Job.Kind="exec"/"push" не
  обрабатывает** — desktop-режим сейчас только для Mac.
- `ZIZ_CODE_AGENTS=on` включает инструменты `code_agents`, `code_task`, `code_task_status`,
  `code_task_cancel`, `code_task_push`, `code_allow_folder` (`internal/agent/codeagent.go`,
  интерфейс `agent.CodeAgents` — сам пакет `agent` не знает ни про GitHub, ни про desktop,
  реализация — `codeAgentsAdapter` в `internal/app/codeagents.go`, тот же приём, что `Computers`/
  `computers` для `computer_task`). GitHub-режим также требует `ZIZ_SECRET_KEY`+`ZIZ_PUBLIC_URL`
  (коннекторы) и `ZIZ_GITHUB_OAUTH_CLIENT_ID/SECRET`; desktop-режим — `ZIZ_DESKTOP_ADDR`.

`data/code_tasks.json` шифруется с контекстом `codeagent/tasks`; старый JSON
мигрируется при открытии с резервной копией до шифрования.
