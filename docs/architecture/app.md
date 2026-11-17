# Пакет / раздел: app

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/app` — запуск: каналы, роутер отправки по префиксу хэндла,
  диспетчер (воркер на контакт, склейка сообщений подряд, «печатает…»),
  общий groupManager (лимиты, test-mode, reply/опросы), команды serve | chat |
  doctor | send | version. Интерфейс плагина — channel.go. Разложен по файлам
  (бывший единый app.go вырос до 2266 строк): main.go (Main, setup, newLLM/
  cloudLLM, connectMCPServers, enabledPlugins), router.go (router, host),
  incoming.go (incoming/incomingLocation/incomingVoice/incomingPollVote,
  allowed), serve.go (serve → startHTTP/registerRoutes/startWatchers/
  startTelegram/startIMessage), tasks.go (advanceTask, watch/tickTasks,
  followup*), outreach.go, google.go (ICS, Google OAuth, почта), cloudbrowser.go
  (startWebBrowser), browserbase.go (изолированное MCP-подключение и
  подтверждение Browserbase), desktop.go (startDesktop, computers), calls.go,
  dispatcher.go, cli.go (chat | doctor | usage | send), usage.go/usage_reports.go
  (запись счётчиков, `/usage`, дневная сводка), birthday.go (проактивные напоминания о днях рождения).
  Новую функциональность — в
  свой файл, не дописывать в существующий: `internal/lint` проваливает тесты,
  если не-тестовый .go-файл в server/ вырастет за 500 строк (кроме короткого
  allowlist для файлов, которые были такими ещё до этого правила).

- `statements.go` (задача 27) принимает разрешённую PDF-выписку в личном
  Telegram-чате после allow-list. Файл разбирается только в памяти; короткий
  согласованный результат управляется фразами «запомни/мои/забудь подписки».

- `photo_pair.go` связывает пустое личное фото с последующим текстом того же
  хэндла в окне 60 секунд, до общего photo-ingress; поэтому работает для
  iMessage, Telegram и любых media-capable плагинов.
