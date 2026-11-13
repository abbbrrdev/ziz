# Ziz — ИИ-друг в мессенджерах

Ziz — персональный ИИ-помощник в стиле folk.com, но для Казахстана. Живёт в
Telegram / WhatsApp / iMessage, помнит человека, пишет первым (напоминания,
чек-ины) и делает дела «до кнопки оплаты»: человек только подтверждает и платит
сам. Автор — Рауан (Астана). Общение с автором — на русском, коротко и по делу.

> **Документация разделена.** Этот файл грузится в каждый запрос — держи его ≤15 КБ.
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
  нотаризации нет — не обходить). Package.swift оставлен для `swift build`.
  Без окна: иконка ✦ в меню-баре. Как Clicky (github.com/dabit3/clicky):
  удерживать ⌃⌥ (PushToTalk.swift, глобальный монитор flagsChanged; <0.3 с или ⌃⌥+клавиша —
  отмена) → «пилюля» у курсора с иконкой приложения впереди, волной и живым текстом
  (Apple Speech ru-RU на устройстве, Listener.swift; без NSSpeechRecognitionUsageDescription
  или разрешения — WAV → /desktop/transcribe). Отпустил → скриншот (Screen.captureShot,
  JPEG ≤1280, окна Ziz исключены) + текст + имя приложения → POST /desktop/ask. Ответ —
  Job «answer»: text (вслух), point (стрелка летит по дуге к элементу с подписью,
  Overlay.point) или paste (TextInserter: буфер + ⌘V в запомненное приложение, старый
  буфер возвращается). ⌥Space — остров у выреза (Island.swift): сказать или напечатать
  то же самое, тоже через /desktop/ask. Токен — в Связке ключей; сам регистрируется,
  меню «Связать с Telegram/WhatsApp…» показывает код. Исполнение задач: CGEvent
  (Input.swift), ScreenCaptureKit, кольцо кликов (Overlay.mark), Esc — стоп.
  voiceAvailable/speechAvailable: без ключей в Info.plist (голый бинарник из Xcode/SwiftPM)
  к микрофону/Speech не обращаемся — иначе macOS убивает приложение.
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

- `entrypoints.md` — `cmd/ziz` (бинарник без WhatsApp) и `whatsapp/` (отдельный модуль с whatsmeow)
- `app.md` — `internal/app` — запуск: каналы, роутер отправки по префиксу хэндла
- `photo.md` — `internal/photo` и фото-действия: одноразовая классификация, приватность, подтверждённые действия
- `agent.md` — `internal/agent` — мозг: persona.go (характер Ziz), tools.go (инструменты)
- `models.md` — `internal/claude`, `internal/openai` — клиенты моделей
- `kino.md` — `internal/kino` — внутренний tRPC kino.kz: sessions.findMovies
- `telegram.md` — `internal/telegram` — Bot API, long polling. Inline-кнопки карточек: `SendCard`/`SendCardPhoto`
- `render.md` — `internal/render` — Markdown (жирный/курсив/ссылки/списки/заголовки), который пишет модель, в
- `action.md` — `internal/action` — короткоживущие opaque id для кнопки/опроса/нумерованного ответа
- `rich.md` — `internal/rich` — канало-нейтральная модель карточки: `Options{Title, Items, Note}` (валидация —
- `widget.md` — `internal/widget` — 4 самодостаточных HTML-шаблона Telegram-виджета (options/confirm/status/
- `task.md` — `internal/task` — долгие дела (Task, Advance, NextCheck/Deadline), ссылки на треды/звонки/виджеты
- `imessage.md` — `internal/imessage` — macOS relay: chat.db/AppleScript через Tailscale, `ZIZ_IMESSAGE=on`
- `group.md` — `internal/group` — нейтральные типы групп и атомарный data/groups.json: нативные и
- `weather.md` — `internal/weather` — Open-Meteo (без ключа): Forecast (мин/макс температура
- `rates.md` — `internal/rates` — курсы НБ РК из nationalbank.kz/rss/rates_all.xml (USD
- `speech.md` — `internal/speech` — расшифровка голосовых через OpenAI
- `mcp.md` — `internal/mcp` — минимальный клиент Model Context Protocol поверх
- `twogis.md` — `internal/twogis` — 2GIS Catalog API (catalog.api.2gis.com/3.0/items, ключ ZIZ_2GIS_KEY, необязателен)
- `osm.md` — `internal/osm` — бесплатный поиск заведений в OpenStreetMap, когда нет ZIZ_2GIS_KEY
- `voice.md` — `internal/voice` — звонки, только stdlib: SIP по UDP (dialer.go: INVITE с digest-auth
- `desktop.md` — `internal/desktop` — Ziz управляет компьютерами людей настоящими мышью и клавиатурой
- `browser.md` — `internal/browser` — headless Google Chrome на сервере через общий `internal/ws` и CDP
- `outreach.md` — `internal/outreach` — переписка Ziz с заведениями в WhatsApp от имени человека
- `rfq.md` — `internal/rfq` — параллельный запрос предложений в `data/rfq.json` (задача 16)
- `web.md` — `internal/web` — публичный HTTP-сервер (`ZIZ_PUBLIC_ADDR`, по умолчанию
- `crypt.md` — `internal/crypt` — AES-256-GCM для секретов на диске (сейчас — токены Google)
- `google.md` — `internal/google` — OAuth 2.0 (authorization code + PKCE) на чистом net/http для
- `mail.md` — `internal/mail` — Gmail REST API (`Client`: Search/Get/CreateDraft/SendDraft/
- `calendar.md` — `internal/calendar` — календарь Ziz: интерфейс `Provider` (List/FreeBusy/Get/
- `people.md` — `internal/people` — приватные дни рождения, предпочтения подарков и проактивные напоминания (`ZIZ_BIRTHDAYS=on`)
- `recipe.md` — `internal/recipe` + каталог: личные автоматизации, публичные проверенные шаблоны и модерация (`ZIZ_RECIPE_GALLERY=on`)
- `store-scheduler-httpapi-config.md` — `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`
- `sites.md` — `internal/sites` + `templates`: 7 HTML-шаблонов мини-сайтов, JSON-хранилище,
  публичные `/i/<slug>`, RSVP, QR и агентские инструменты (`ZIZ_SITES=on`)
- `deploy.md` — `deploy/` — systemd-сервис и deploy-server.sh (Ubuntu-сервер)

## Темы (подробно — docs/architecture/topics/<файл>.md)

- `groups.md` — Групповые чаты
- `user-city.md` — Город пользователя (не спрашиваем напрямую)
- `events-afisha.md` — Афиша (не кино): концерты, театр, стендап, спорт, туры, детям, искусство
- `briefing.md` — Утренний брифинг
- `voice-messages.md` — Голосовые сообщения
- `mcp-servers.md` — MCP-серверы (дополнительные инструменты агента)
- `connectors-oauth.md` — Личные MCP-коннекторы и OAuth
- `model-cascade.md` — Каскад моделей (локальная → облачная)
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
