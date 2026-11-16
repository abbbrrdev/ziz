# Пакет / раздел: speech

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/speech` — расшифровка голосовых через OpenAI
  POST /v1/audio/transcriptions (multipart), модель ZIZ_STT_MODEL (по
  умолчанию gpt-4o-mini-transcribe). Ключ — OPENAI_API_KEY независимо от
  ZIZ_PROVIDER (Config.OpenAIKey хранится отдельно от Config.APIKey). Язык
  не передаём — модель определяет сама (ru/kk/en). `speech.New("", …)`
  возвращает nil, и Transcribe на nil-клиенте отдаёт ErrUnsupported — так
  вызывающему коду не нужен отдельный nil-чек.

Исходящий TTS использует тот же OpenAI API key (`OPENAI_API_KEY`), POST
`/v1/audio/speech`, модель `tts-1`, формат `opus` (Ogg/Opus). Интерфейс
`speech.Synthesizer` позволяет заменить провайдера. Лимит — 600 символов на
запрос, голос и скорость — `ZIZ_TTS_VOICE` и `ZIZ_TTS_SPEED`. Отправка доступна
только в личных чатах: Telegram sendVoice, WhatsApp audio/PTT, iMessage relay
вложением; конвертер и новые зависимости не нужны. На голосовое сообщение
ответ голосом включается автоматически, явную настройку запоминает store.
