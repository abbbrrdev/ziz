# Ziz — ИИ-друг в мессенджерах

Ziz — персональный ИИ-помощник в стиле folk.com, но для Казахстана. Живёт в
Telegram / WhatsApp / iMessage, помнит человека, пишет первым (напоминания,
чек-ины) и делает дела «до кнопки оплаты»: человек только подтверждает и платит
сам. Автор — Рауан (Астана). Общение с автором — на русском, коротко и по делу.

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
- Хранилище: data/state.json (атомарная запись), WhatsApp-сессия: data/whatsapp.db.
- Логи: log/slog. Тексты для пользователя — на русском, без markdown.

## Структура
- `cmd/ziz` — бинарник без WhatsApp (`app.Main()`).
- `whatsapp/` — отдельный Go-модуль: `app.Main(&channel{})` + whatsmeow.
- `internal/app` — запуск: каналы, роутер отправки по префиксу хэндла,
  диспетчер (воркер на контакт, склейка сообщений подряд, «печатает…»),
  команды serve | chat | doctor | send | version. Интерфейс плагина — channel.go.
- `internal/agent` — мозг: persona.go (характер Ziz), tools.go (инструменты),
  agent.go (цикл tool-use, история, разбивка ответа на пузыри через `---`).
- `internal/claude`, `internal/openai` — клиенты моделей.
- `internal/kino` — внутренний tRPC kino.kz: sessions.findMovies,
  sessions.getSessions; город — cookie `city` (1 Астана, 2 Алматы);
  buy_url = /ru/movie/{id}/tickets/{session_id}?cinemaId=&cityId=.
- `internal/telegram` — Bot API, long polling.
- `internal/imessage` — macOS: читает ~/Library/Messages/chat.db через sqlite3,
  отправляет через osascript. Работает только на Mac с Full Disk Access.
- `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`.
- `deploy/` — systemd-сервис и deploy-server.sh (Ubuntu-сервер),
  launchd plist (Mac), скрипты для отдельного macOS-пользователя.

## Хэндлы (id собеседника)
- Telegram: `tg:<chat_id>`; WhatsApp: `wa:<jid>`; iMessage: `+7…` или email.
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

## Запуск
- `./bin/ziz-wa doctor` — проверка ключей, каналов, kino.kz.
- `./bin/ziz-wa` — бот (Telegram + WhatsApp). `./bin/ziz-wa chat` — в терминале.

## Состояние (ноябрь 2026)
- Работает: Telegram (@Act1on1Bot), WhatsApp (номер +77077287356, WhatsApp
  Business, привязан как связанное устройство), kino.kz, память, напоминания.
- iMessage: ждёт активации номера на iPhone / отдельного Apple ID.
- Идеи в очереди: утренний брифинг (Open-Meteo погода+смог, курс НБ РК
  nationalbank.kz/rss/rates_all.xml, время намаза Aladhan), голосовые
  сообщения, MCP-клиент (веб-поиск), SMS-канал (USB-модем / Android-шлюз),
  бронь kino.kz до экрана оплаты, рестораны через Broni.
