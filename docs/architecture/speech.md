# Пакет / раздел: speech

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/speech` — расшифровка голосовых через OpenAI
  POST /v1/audio/transcriptions (multipart), модель ZIZ_STT_MODEL (по
  умолчанию gpt-4o-mini-transcribe). Ключ — OPENAI_API_KEY независимо от
  ZIZ_PROVIDER (Config.OpenAIKey хранится отдельно от Config.APIKey). Язык
  не передаём — модель определяет сама (ru/kk/en). `speech.New("", …)`
  возвращает nil, и Transcribe на nil-клиенте отдаёт ErrUnsupported — так
  вызывающему коду не нужен отдельный nil-чек.
