# Пакет / раздел: entrypoints

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `cmd/ziz` — бинарник без WhatsApp (`app.Main()`).

- `whatsapp/` — отдельный Go-модуль: `app.Main(&channel{})` + whatsmeow.
