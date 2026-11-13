# Пакет / раздел: store-scheduler-httpapi-config

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`.
  `ZIZ_BIRTHDAYS=on` включает отдельный `data/people.json`; напоминания используют существующий
  `ZIZ_PROACTIVE_MAX_DAY`, а не свой лимит.
