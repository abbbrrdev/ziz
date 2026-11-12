# Голосовые сообщения

- `app.Host.IncomingVoice(handle, audio []byte, mime string, ids...)` —
  параллель `Incoming`/`IncomingLocation`. Канал скачивает голосовое
  целиком в память (на диск не пишем) и отдаёт байты сюда; `app.incomingVoice`
  (internal/app/app.go) расшифровывает через `internal/speech` и кормит
  агенту текст, обёрнутый в `[Голосовое сообщение, распознано автоматически…]`
  — тот же приём, что у `incomingLocation`, модель сама решает, насколько
  доверять расшифровке, и может переспросить, если она сомнительная.
- `app.MaxVoiceDuration` (3 минуты, internal/app/channel.go) — общий лимит
  для Telegram и WhatsApp. Длиннее лимита — канал НЕ скачивает файл, сразу
  зовёт `Incoming` с текстом-подсказкой «попроси покороче», как телеграмный
  `/start` подставляет свой текст.
- Telegram: `telegram.Client.Poll` разбирает `message.voice` и `message.audio`
  в `Voice{FileID, MIME, Duration}`; `DownloadFile` — getFile → скачивание по
  `/file/bot<token>/<path>`. Обрабатывается прямо в `serve()` (Telegram не
  плагин), не через Host.
- WhatsApp: `e.Message.GetAudioMessage()` → `cli.Download(ctx, audio)`
  (whatsmeow сам расшифровывает медиа) → `Host.IncomingVoice`.
- Нет OPENAI_API_KEY (например ZIZ_PROVIDER=anthropic без него) —
  `app.speech` == nil, голосовые вежливо не поддерживаются, текстом агент
  отвечает как обычно.
- «Печатает…» на время расшифровки — `app.showTyping` (общий хелпер,
  его же использует воркер диспетчера во время ответа модели).
