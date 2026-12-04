# Ziz — ИИ-друг в мессенджерах

Ziz — персональный ИИ-помощник в стиле folk.com, но для Казахстана. Живёт в
Telegram / WhatsApp / iMessage, помнит человека, пишет первым (напоминания,
чек-ины) и делает дела «до кнопки оплаты»: человек только подтверждает и платит
сам. Автор — Рауан (Астана). Общение с автором — на русском, коротко и по делу.

> **Документация разделена.** Этот файл грузится в каждый запрос — держи его ≤13 КБ.
> Перед работой с пакетом прочитай `docs/architecture/<пакет>.md`, по теме — `docs/architecture/topics/<тема>.md`.
> Подробности новых функций пиши туда, а сюда — одну строку в индекс. История — `docs/history.md`,
> текущее состояние и следующие шаги — `docs/tasks/HANDOFF.md`.

## Структура репозитория
- `server/` — Go-сервер (модуль github.com/rauan/ziz): cmd/, internal/, whatsapp/ (свой go.mod),
  deploy/, Makefile, .env, data/, bin/. Пути вида `internal/…` ниже — внутри server/.
- `macos/` — Ziz для Mac (Swift). `make macos` / `macos/build.sh` → Ziz.xcodeproj (XcodeGen,
  не в git) → ⌘R в Xcode; `macos/build.sh app` — сборка из терминала. Интерфейс, горячие
  клавиши и разрешения — `docs/architecture/desktop.md`.
- `windows/` — Ziz для Windows (Go, свой go.mod, только syscall). `make windows` →
  windows/bin/Ziz.exe. Трей, горячие клавиши, автозапуск — `docs/architecture/desktop.md`.
- Корневой Makefile: `make test | server | deploy | macos | windows`.

## Продукт
- Цель: убрать рутину у людей в Казахстане (кино, брони, напоминания, курс,
  погода, позже — рестораны через звонки Broni, Kaspi-сценарии).
- Принцип оплаты: агент доводит заказ до оплаты, деньги и данные карт НИКОГДА
  не проходят через Ziz; человек платит сам (ссылка / Apple Pay / Kaspi).
- Сейчас закрытый тест: отвечает только контактам из ZIZ_ALLOWED_HANDLES.

## Стек и принципы кода
- Go 1.25+, ядро — стандартная библиотека + `github.com/gin-gonic/gin`
  (только транспорт HTTP, `internal/httpx`, детали — `httpx.md`).
- Прочие внешние зависимости — только в отдельных модулях-плагинах
  (сейчас `whatsapp/`, go 1.26, whatsmeow + modernc sqlite).
- Модель: OpenAI Responses API (gpt-6-luna) или Anthropic Messages API —
  выбирается ZIZ_PROVIDER; агенту всё равно (общие типы в internal/claude).
- Хранилище: data/state.json (атомарная запись), data/groups.json (опросы групп),
  WhatsApp-сессия: data/whatsapp.db.
- Логи: log/slog. Тексты для пользователя — на русском, без markdown.

## Пакеты server/internal (подробно — docs/architecture/<файл>.md)

- `entrypoints.md` — `cmd/ziz`/`whatsapp/`: бинарник без/с WhatsApp
- `httpx.md` — `internal/httpx`: мост net/http-маршрутов на `gin.Engine`
- `app.md` — запуск, каналы, роутер по префиксу хэндла
- `photo.md` — `internal/photo` и `internal/photoaction`: классификация фото и подтверждаемые действия (`ZIZ_PHOTO_ACTIONS=on`)
- `photo-shop.md` — поиск вещи по фото через Search MCP
- `agent.md` — `internal/agent`: мозг — persona.go (характер), tools.go (инструменты)
- `models.md` — клиенты моделей (claude/openai)
- `kino.md` — tRPC kino.kz, sessions.findMovies; бронь места и заказ (`ZIZ_KINO_BOOKING=on`, сейчас off — см. ticketon.md)
- `ticketon.md` — REST ticketon.kz: каталог/сеансы/карта зала; бронь экспериментальна (`ZIZ_TICKETON_BOOKING=on`)
- `telegram.md` — `internal/telegram`: Bot API, long polling, `SendCard`/`SendCardPhoto`
- `render.md` — Markdown модели → HTML
- `action.md` — id для кнопки/опроса/нумерованного ответа
- `rich.md` — `internal/rich`: канало-нейтральная карточка `Options`, кнопки `ask_choice` (`ZIZ_BUTTONS=on`)
- `widget.md` — 4 HTML-шаблона Telegram-виджета
- `task.md` — долгие дела (Task, Advance, NextCheck/Deadline)
- `imessage.md` — `internal/imessage`: macOS relay через Tailscale (`ZIZ_IMESSAGE=on`)
- `meetup.md` — групповые встречи (`ZIZ_MEETUP=on`, звонок для бронирования при `ZIZ_LIVE_CALLS=on`)
- `group.md` — `internal/group`+`grouphistory`: группы, опросы, сводки (`ZIZ_GROUP_CATCHUP=on`)
- `weather.md` — Open-Meteo, прогноз и качество воздуха
- `rates.md` — курсы НБ РК (nationalbank.kz RSS)
- `speech.md` — распознавание голосовых и TTS OpenAI
- `usage.md` — `internal/usage`: приватный учёт использования/расходов (`ZIZ_USAGE=on`)
- `onboarding.md` — `internal/onboarding`: доступ allowlist/invite/open, инвайты, лист ожидания
- `mcp.md` — минимальный клиент MCP
- `twogis.md` — `internal/twogis`: 2GIS — лишь запасной демо-ключ, кэш+лимит (`ZIZ_2GIS_KEY`)
- `osm.md` — заведения в OpenStreetMap, офлайн-адреса по координатам (`cmd/ziz-places`)
- `voice.md` — звонки на stdlib, SIP/UDP; `ZIZ_LIVE_CALLS=on` включает экспериментальный фильтрованный SIP с согласованием условий и одним повтором (задачи 56–57)
- `desktop.md` — `internal/desktop`: управление компьютером только через agent-desktop
- `document-templates.md` — документ по образцу с компьютера (`ZIZ_DOC_TEMPLATES=on`)
- `browser.md` — `internal/browser`: локальный headless Chrome через `internal/ws` и CDP
- `browserbase.md` — `internal/browserbase`: Browserbase MCP (`ZIZ_BROWSERBASE=on`)
- `outreach.md` — переписка с заведениями в WhatsApp
- `order-flow.md` — `internal/orderflow`: Ziz сам доводит заказ в сети (точки → карточка → WhatsApp заведения → итог в тот же чат); адреса точек — ещё `internal/chainsite`
- `rfq.md` — параллельный запрос предложений
- `web.md` — публичный HTTP-сервер (`ZIZ_PUBLIC_ADDR`)
- `crypt.md` — AES-256-GCM для секретов на диске
- `internal/redact`: `Secret(err, ...secrets)` вычищает токены/ключи из текста ошибки перед логом
- `memory.md` — `internal/memory`: зашифрованная долгая личная память, RAG и TTL (`ZIZ_MEMORY=on`)
- `google.md` — `internal/google`: OAuth 2.0 (code+PKCE) для Google
- `mail.md` — `internal/mail`: Gmail REST API — поиск/чтение/черновики/отправка
- `calendar.md` — `internal/calendar`: календарь Ziz — Google или встроенный
- `gtasks.md` — Google Задачи (`ZIZ_GTASKS=on`)
- `classroom.md` — Google Classroom, чтение (`ZIZ_CLASSROOM=on`)
- `people.md` — дни рождения, подарки (`ZIZ_BIRTHDAYS=on`)
- `gov.md` — сроки документов/авто (`ZIZ_GOV=on`)
- `statements.md` — разбор PDF-выписок (`ZIZ_STATEMENTS=on`)
- `code-agents.md` — `internal/codeagent`: Codex/Claude Code/Cursor через GitHub или CLI (`ZIZ_CODE_AGENTS=on`)
- `recipe.md` — `internal/recipe`+каталог: автоматизации, шаблоны (`ZIZ_RECIPE_GALLERY=on`)
- `store-scheduler-httpapi-config.md` — `internal/store`, `scheduler`, `httpapi`, `config`
- `sites.md` — `internal/sites`+`templates`: мини-сайты, RSVP, QR (`ZIZ_SITES=on`)
- `watch.md` — RSS/Atom-наблюдатели (`ZIZ_WATCHERS=on`)
- `elder.md` — режим для старших (`ZIZ_ELDER=on`)
- `helpers.md` — `internal/helpers`: мини-помощники, `/h/<slug>` (`ZIZ_HELPERS=on`)
- `documents.md` — `internal/docgen`+`docstore`+`docgenai`: Excel/Word/PowerPoint (`ZIZ_DOCS=on`)
- `business.md` — `internal/business`: Telegram Business, приватные черновики ответов (`ZIZ_TG_BUSINESS=on`); `internal/businessmode`: профили компаний (в разработке)
- `research.md` — `internal/research`: план, веб-поиски, отчёт в Word (`ZIZ_RESEARCH=on`)
- `stickers.md` — `internal/imagegen`+`sticker`: пак стикеров (`ZIZ_STICKERS=on`)
- `photo-edit.md` — `internal/photoedit`: редактура товарных фото (`ZIZ_PHOTO_EDIT=on`)
- `flights.md` — `internal/flights`: поиск и слежение за ценой авиабилетов (`ZIZ_FLIGHTS=on`)
- `mobile-api.md` — `internal/mobileapi`: API мобильного приложения (`ZIZ_MOBILE=on`)
- `heroes.md` — оригинальные ИИ-герои, отдельная память и модерация (`ZIZ_HEROES=on`)
- `boardgames.md` — `internal/boardgames`: собрать компанию на настолки, опрос/ссылка, поиск места (`ZIZ_BOARDGAMES=on`)
- `communities.md` — `internal/communities`: сообщества по интересам (`ZIZ_COMMUNITIES=on`)
- `prompt-eval.md` — сценарная проверка промптов и стоимость
- `code-context.md` — локальный MCP-сервер поиска по коду (`tools/code-context`)
- `platonus.md` — `internal/platonus`: личный кабинет вуза (`ZIZ_PLATONUS=on`)
- `deploy.md` — `deploy/`: systemd-сервис, Cloudflare Tunnel, мониторинг и deploy-server.sh

## Темы (подробно — docs/architecture/topics/<файл>.md)

- `groups.md` — Групповые чаты
- `user-city.md` — Город пользователя (не спрашиваем напрямую)
- `events-afisha.md` — Афиша (не кино): концерты, театр, спорт и другие события
- `briefing.md` — Утренний брифинг
- `voice-messages.md` — Голосовые сообщения
- `mcp-servers.md` — MCP-серверы (дополнительные инструменты агента)
- `connectors-oauth.md` — Личные MCP-коннекторы и OAuth
- `model-cascade.md` — каскад моделей: локальная → облачная
- `whatsapp-bookings.md` — Брони через WhatsApp (рестораны, барберы, салоны…)

## Хэндлы (id собеседника)
- Telegram: `tg:<chat_id>`; WhatsApp: `wa:<jid>`; iMessage: `+7…` или email.
- Группы: `tgg:<chat_id>`, `wag:<jid>@g.us`, `img:<chat guid>`; это отдельные
  владельцы истории, дел и напоминаний. Автор группы остаётся личным хэндлом.
- Allow-list принимает также `@username` (TG) и `+7…` для WhatsApp.

## Как добавлять навык
Новый инструмент — в `internal/agent/tools.go`: описание, JSON-схема, run().
Модель сама решает, когда вызывать. Факты — только из инструментов, не выдумывать.

## Как работать с проектом (важно)
- Меняй код прямо в этой папке. Никаких архивов/tgz и копий проекта.
- После правок: `make test`, затем сборка:
  `make build` (bin/ziz, Mac) или `make wa` (bin/ziz-wa, с WhatsApp).
  Для сервера: `make wa-server` → `deploy/deploy-server.sh user@host`.
- Не перезаписывай бинарники в bin/ на месте копированием — macOS убивает
  такой бинарник (кэш подписи). Только пересборка через go build.
- `.env` содержит ключи — не печатать его содержимое, не коммитить.
- Новая функциональность — отдельный файл, не дописывай в существующий большой (особенно
  `internal/app/app.go`-наследники и `serve()` в serve.go — вместо этого своя функция `startX`
  в своём файле). Не-тестовый .go-файл в `server/` ≤500 строк — иначе `internal/lint` провалит тесты.
- Любое изменение `internal/*/prompts/*.md` — прогони `tools/prompt-eval` до/после, приложи
  к отчёту сводку (`lang`/`tools`/`confirm_seen`) по сценариям: `cd tools/prompt-eval && go run .
  -env ../../server/.env -out /tmp/after.json` (`-category language` — только языковые, `-limit N` — смок-тест).

## Запуск
- `./bin/ziz-wa doctor` — проверка ключей, каналов, kino.kz, MCP-серверов.
- `./bin/ziz-wa` — бот (Telegram + WhatsApp). `./bin/ziz-wa chat` — в терминале.

## Прод-сервер
- botest, доступ/деплой/логи — `docs/architecture/deploy.md`.
