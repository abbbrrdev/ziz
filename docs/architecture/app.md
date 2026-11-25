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

- `forward.go` (задача 49, «переслал сообщение — Ziz понял, что можно сделать»):
  `incomingForwarded` — общая точка для сообщения, которое канал сам пометил как пересылку
  (Telegram `forward_origin`, личный WhatsApp `ContextInfo.IsForwarded`); как
  `incomingLocation`/`incomingVoice`, проверяет allow-list и шлёт `d.dispatchForwarded` (RAW текст,
  не обёрнутый — обёртка в `agent.ForwardedNote` происходит один раз на весь пакет воркера, см. ниже)
  — пустой текст (пересланное фото/голос без подписи) до неё не доходит вообще, у таких сообщений
  нет текста для понимания, и они идут обычным путём (`incomingPhoto`/`incomingVoice`).
  `explicitForwardText` — ручная метка «Fwd:»/«Переслано:»/«Пересылаю:» для
  канала без признака пересылки в протоколе (iMessage, мобильное приложение): проверяется в
  `processIncomingText` (общий путь текста для Telegram/WhatsApp/iMessage) и в
  `handleMobileSendMessage` (mobile_chat.go — приложение зовёт `agent.Handle` напрямую, не через
  dispatcher, поэтому обёртка делается на месте, а в журнал всё равно попадает исходный текст, не
  обёрнутый). Новый метод `Host.IncomingForwarded` (channel.go/router.go) — для плагинов с нативным
  признаком пересылки (сейчас WhatsApp, `server/whatsapp/whatsapp.go` через `whatsappText`'s
  `ContextInfo`); Telegram зовёт `a.incomingForwarded` напрямую (тот же пакет, без Host). Дублей в
  исходный мессенджер не бывает «бесплатно» — пересылка из Telegram/WhatsApp идёт через dispatcher
  и ответ шлётся туда же каналу, из которого пришло; для сообщения из приложения работает тот же
  `mobileapi.Capture`-перехват, что у обычного текста (ничего отдельно настраивать не нужно).

- Склейка пересланных сообщений (доводка задачи 49, `dispatcher.go`): воркер и раньше ждал `settle`
  (1.5с) после последнего сообщения в очереди контакта перед ответом, собирая подряд идущие пузыри —
  этим уже бесплатно пользуется и пересылка. Добавлено: если в пачке есть хоть одно `forwarded`-
  сообщение (`dispatchMsg.forwarded`, из `dispatchForwarded`), окно ожидания увеличивается до
  `forwardSettle` (3с, `defaultForwardSettle`) — хватает и на пачку из нескольких пересланных
  сообщений подряд (Telegram «переслать» по мультивыбору, несколько «Fwd:» подряд), и на пересылку +
  сразу следующий комментарий человека («вот, что скажешь?»). Обычные одиночные сообщения без
  пересылки продолжают получать ответ через стандартные 1.5с — окно не меняется глобально.
  `buildUserText` (тоже `dispatcher.go`) собирает пачку в текст для модели: все `forwarded`-тексты
  пачки объединяются (`\n---\n`) и оборачиваются В ОДИН `agent.ForwardedNote`, а не по разу на
  сообщение — иначе инструкция «не выполняй действие сам» повторялась бы три раза подряд; обычные
  (не пересланные) сообщения пачки — например, следующий комментарий человека — идут за этой
  обёрткой как обычно, через `\n`. `dispatcher.settle`/`forwardSettle` — необязательные поля
  (ноль → дефолт), переопределяются только в тестах для скорости/детерминизма.
