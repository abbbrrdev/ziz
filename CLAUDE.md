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
- `server/` — Go-сервер (модуль github.com/rauan/ziz): cmd/, internal/, whatsapp/ (свой
  go.mod), deploy/, Makefile, .env, data/, bin/. Все пути ниже вида `internal/…` —
  внутри server/. Скрипты считают пути от server/ (`cd "$(dirname "$0")/.."`).
- `macos/` — Ziz для Mac (Swift). Проект Xcode генерируется XcodeGen из macos/project.yml
  (`make macos` / `macos/build.sh` → Ziz.xcodeproj, не в git → ⌘R в Xcode; адрес сервера
  из server/.env ZIZ_DESKTOP_URL → $(ZIZ_SERVER) в Info.plist; Team ID — из сертификата
  Apple Development). `macos/build.sh app` — сборка из терминала (XProtect её блокирует,
  нотаризации нет — не обходить). Package.swift оставлен для `swift build`; интерфейс,
  горячие клавиши и разрешения — в `docs/architecture/desktop.md`.
- `windows/` — Ziz для Windows (Go, свой go.mod, только syscall): иконка в трее с меню,
  Ctrl+Alt+Space — панель сверху с полем ввода (EDIT) + шар у курсора + запись winmm с
  авто-стопом; SendInput, GDI BitBlt, PowerShell System.Speech; окна исключены из
  скриншотов (WDA_EXCLUDEFROMCAPTURE). Опционально большая кнопка «Помоги» (F9).
  `make windows` → windows/bin/Ziz.exe (адрес сервера вшит через -X main.defaultServer),
  сам регистрируется и ставит автозапуск (HKCU\…\Run).
- Корневой Makefile: `make test | server | deploy | macos | windows`.

## Продукт
- Цель: убрать рутину у людей в Казахстане (кино, брони, напоминания, курс,
  погода, позже — рестораны через звонки Broni, Kaspi-сценарии).
- Принцип оплаты: агент доводит заказ до оплаты, деньги и данные карт НИКОГДА
  не проходят через Ziz; человек платит сам (ссылка / Apple Pay / Kaspi).
- Сейчас закрытый тест: отвечает только контактам из ZIZ_ALLOWED_HANDLES.

## Стек и принципы кода
- Go 1.24+, ядро — ТОЛЬКО стандартная библиотека (ноль внешних зависимостей).
- Внешние зависимости допускаются только в отдельных модулях-плагинах
  (сейчас `whatsapp/`, go 1.26, whatsmeow + modernc sqlite).
- Модель: OpenAI Responses API (gpt-6-luna) или Anthropic Messages API —
  выбирается ZIZ_PROVIDER; агенту всё равно (общие типы в internal/claude).
- Хранилище: data/state.json (атомарная запись), data/groups.json (опросы и счётчики групп,
  без обычной переписки), WhatsApp-сессия: data/whatsapp.db.
- Логи: log/slog. Тексты для пользователя — на русском, без markdown.

## Пакеты server/internal (подробно — docs/architecture/<файл>.md)

- `entrypoints.md` — `cmd/ziz` и `whatsapp/`: бинарник без/с WhatsApp (свой модуль, whatsmeow)
- `app.md` — `internal/app`: запуск, каналы, роутер по префиксу хэндла
- `photo.md` — `internal/photo`: разовая классификация фото, confirm-действия
- `photo-shop.md` — поиск вещи по фото через Search MCP, покупка в Казахстане
- `agent.md` — `internal/agent`: мозг — persona.go (характер), tools.go (инструменты)
- `models.md` — `internal/claude`, `internal/openai`: клиенты моделей
- `kino.md` — `internal/kino`: tRPC kino.kz, sessions.findMovies
- `telegram.md` — `internal/telegram`: Bot API, long polling, карточки `SendCard`/`SendCardPhoto`
- `render.md` — `internal/render`: Markdown модели → HTML
- `action.md` — `internal/action`: id для кнопки/опроса/нумерованного ответа
- `rich.md` — `internal/rich`: канало-нейтральная карточка `Options{Title, Items, Note}`
- `rich.md` — `internal/rich`: карточки выбора и короткие кнопки `ask_choice` (`ZIZ_BUTTONS=on`)
- `widget.md` — `internal/widget`: 4 HTML-шаблона Telegram-виджета
- `task.md` — `internal/task`: долгие дела (Task, Advance, NextCheck/Deadline)
- `imessage.md` — `internal/imessage`: macOS relay через Tailscale (`ZIZ_IMESSAGE=on`), operator alerts (`ZIZ_IMESSAGE_RELAY_ALERT_*`)
- `group.md` — `internal/group` + `grouphistory`: группы, опросы и opt-in зашифрованные сводки до 48 ч (`ZIZ_GROUP_CATCHUP=on`)
- `weather.md` — `internal/weather`: Open-Meteo, прогноз и качество воздуха
- `rates.md` — `internal/rates`: курсы НБ РК (nationalbank.kz RSS)
- `speech.md` — `internal/speech`: распознавание голосовых и TTS OpenAI (OGG/Opus)
- `usage.md` — `internal/usage`: приватный учёт использования и оценок расходов (`ZIZ_USAGE=on`)
- `onboarding.md` — `internal/onboarding` + `app/onboarding.go`: доступ allowlist/invite/open, инвайты, лист ожидания и приватное первое знакомство
- `mcp.md` — `internal/mcp`: минимальный клиент Model Context Protocol
- `twogis.md` — `internal/twogis`: 2GIS Catalog API (`ZIZ_2GIS_KEY`, опционально)
- `osm.md` — `internal/osm`: заведения в OpenStreetMap без `ZIZ_2GIS_KEY`
- `voice.md` — `internal/voice`: звонки на stdlib, SIP по UDP
- `desktop.md` — `internal/desktop`: Ziz управляет компьютером только через agent-desktop (дерево доступности); без него на клиенте — «обновите Ziz» (задача 44/45). Mac: остров у выреза и «пилюля» у курсора без иконок, без озвучки ответов.
- `document-templates.md` — документ по образцу с компьютера: `internal/invoice`+`numword`+`docread`+`googledocs`, новые Job `read_file`/`write_file`, `TemplateDocRunner` (`ZIZ_DOC_TEMPLATES=on`, задача 46 — число повторно использовано, не путать с логами desktop.md)
- `browser.md` — `internal/browser`: локальный headless Chrome через `internal/ws` и CDP
- `browserbase.md` — `internal/browserbase`: Browserbase MCP с кодовой политикой безопасности (`ZIZ_BROWSERBASE=on`)
- `outreach.md` — `internal/outreach`: переписка с заведениями в WhatsApp
- `rfq.md` — `internal/rfq`: параллельный запрос предложений (задача 16)
- `web.md` — `internal/web`: публичный HTTP-сервер (`ZIZ_PUBLIC_ADDR`)
- `crypt.md` — `internal/crypt`: AES-256-GCM для секретов на диске
- `internal/redact`: `Secret(err, ...secrets)` вычищает токены/ключи из текста ошибки перед логом — любой HTTP-клиент с секретом в URL/заголовке оборачивает так ошибки `.Do()`
- `memory.md` — `internal/memory`: зашифрованная долгая личная память, RAG и TTL (`ZIZ_MEMORY=on`)
- `google.md` — `internal/google`: OAuth 2.0 (code+PKCE) для Google
- `mail.md` — `internal/mail`: Gmail REST API — поиск, чтение, черновики, отправка
- `calendar.md` — `internal/calendar`: календарь Ziz — Google или встроенный
- `gtasks.md` — `internal/gtasks`: Google Задачи (`ZIZ_GTASKS=on`)
- `classroom.md` — `internal/classroom`: Google Classroom, чтение (`ZIZ_CLASSROOM=on`)
- `people.md` — `internal/people`: дни рождения, подарки (`ZIZ_BIRTHDAYS=on`)
- `gov.md` — `internal/gov`: сроки документов/авто (`ZIZ_GOV=on`)
- `statements.md` — `internal/statements`: разбор PDF-выписок (`ZIZ_STATEMENTS=on`)
- `code-agents.md` — `internal/codeagent`: Codex/Claude Code/Cursor через GitHub или CLI на компьютере (`ZIZ_CODE_AGENTS=on`)
- `recipe.md` — `internal/recipe`+каталог: автоматизации, шаблоны (`ZIZ_RECIPE_GALLERY=on`)
- `store-scheduler-httpapi-config.md` — `internal/store`, `scheduler`, `httpapi`, `config`
- `sites.md` — `internal/sites`+`templates`: мини-сайты, RSVP, QR (`ZIZ_SITES=on`)
- `watch.md` — `internal/watch`: RSS/Atom-наблюдатели (`ZIZ_WATCHERS=on`)
- `elder.md` — `internal/elder`: режим для старших (`ZIZ_ELDER=on`, задача 19)
- `helpers.md` — `internal/helpers`: мини-помощники, `/h/<slug>` (`ZIZ_HELPERS=on`)
- `documents.md` — `internal/docgen`+`docstore`: Excel/Word/PowerPoint, OG-preview `/d/<token>` + `?dl=1` (`ZIZ_DOCS=on`, задача 30);
  `docgenai`+`wikimedia`: `doc_generate` сам пишет содержимое через Qwen/облако, факт-чек, фото Commons (задача 30b)
- `business.md` — `internal/business`: Telegram Business, приватные черновики ответов с TTL (`ZIZ_TG_BUSINESS=on`, задача 32)
- `research.md` — `internal/research`: `research_start` — план, веб-поиски, чтение страниц (robots.txt), отчёт в Word (`ZIZ_RESEARCH=on`, задача 34)
- `stickers.md` — `internal/imagegen`+`sticker`: `create_stickers` — пак из 6-12 картинок (OpenAI gpt-image-1-mini), Telegram-стикерсет или PNG-файлы (`ZIZ_STICKERS=on`, задача 37)
- `deploy.md` — `deploy/`: systemd-сервис и deploy-server.sh

## Темы (подробно — docs/architecture/topics/<файл>.md)

- `groups.md` — Групповые чаты
- `user-city.md` — Город пользователя (не спрашиваем напрямую)
- `events-afisha.md` — Афиша (не кино): концерты, театр, стендап, спорт, туры, детям, искусство
- `briefing.md` — Утренний брифинг
- `voice-messages.md` — Голосовые сообщения
- `mcp-servers.md` — MCP-серверы (дополнительные инструменты агента)
- `connectors-oauth.md` — Личные MCP-коннекторы и OAuth
- `model-cascade.md` — каскад моделей (локальная → облачная; `/no_think` только для Qwen3 thinking, не Instruct)
- `whatsapp-bookings.md` — Брони через WhatsApp (рестораны, барберы, салоны…)

## Хэндлы (id собеседника)
- Telegram: `tg:<chat_id>`; WhatsApp: `wa:<jid>`; iMessage: `+7…` или email.
- Группы: `tgg:<chat_id>`, `wag:<jid>@g.us`, `img:<chat guid>`; это отдельные
  владельцы истории, дел и напоминаний. Автор группы остаётся личным хэндлом.
- Allow-list принимает также `@username` (TG) и `+7…` для WhatsApp.

## Как добавлять навык
Новый инструмент — в `internal/agent/tools.go`: описание, JSON-схема, run().
Модель сама решает, когда вызывать. Факты (цены, расписания) — только из
инструментов, не выдумывать.

## Как работать с проектом (важно)
- Меняй код прямо в этой папке. Никаких архивов/tgz и копий проекта.
- После правок: `make test`, затем сборка:
  `make build` (bin/ziz, Mac) или `make wa` (bin/ziz-wa, с WhatsApp).
  Для сервера: `make wa-server` → `deploy/deploy-server.sh user@host`.
- Не перезаписывай бинарники в bin/ на месте копированием — macOS убивает
  такой бинарник (кэш подписи). Только пересборка через go build.
- `.env` содержит ключи — не печатать его содержимое, не коммитить.
- Новая функциональность — отдельный файл, не дописывай в существующий большой (особенно
  `internal/app/app.go`-наследники и `serve()` в internal/app/serve.go — туда тянет дописать
  ещё одну ветку или `wg.Add(1); go func(){...}()`; вместо этого — своя функция `startX` в своём
  файле). Не-тестовый .go-файл в `server/` не должен превышать 500 строк — `internal/lint`
  проваливает тесты, если это случится.

## Запуск
- `./bin/ziz-wa doctor` — проверка ключей, каналов, kino.kz, MCP-серверов.
- `./bin/ziz-wa` — бот (Telegram + WhatsApp). `./bin/ziz-wa chat` — в терминале.

## Прод-сервер
- Ziz работает на заводском сервере botest (Ubuntu 26.04, x86_64), systemd-сервис `ziz`
  в /opt/ziz под пользователем ziz. Доступ: `ssh botest@100.95.143.21` (Tailscale),
  в локальной сети 192.168.1.85.
- Деплой только с Mac: `make test && make wa-server && deploy/deploy-server.sh botest@100.95.143.21`.
  Скрипт сам берёт бинарник с WhatsApp, раскрывает ключи из Keychain, переносит
  state.json и whatsapp.db только при первой установке.
- Логи: `ssh -t botest@100.95.143.21 sudo journalctl -u ziz -f`.
- Выгрузка заведений OpenStreetMap: `scp deploy/update-places.sh botest@100.95.143.21: &&
  ssh -t botest@100.95.143.21 bash update-places.sh --install` (один раз; дальше сама раз в неделю).
- Сессия WhatsApp живёт на сервере — не запускать `bin/ziz-wa` на Mac с той же
  папкой data/ (и вообще одну копию бота на один токен/номер).
