# Пакет / раздел: store-scheduler-httpapi-config

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`.
  `ZIZ_BIRTHDAYS=on` включает отдельный `data/people.json`; напоминания используют существующий
  `ZIZ_PROACTIVE_MAX_DAY`, а не свой лимит.
- `ZIZ_ACCESS=allowlist|invite|open` (по умолчанию `allowlist`) задаёт приём новых личных
  пользователей; `ZIZ_NEW_USERS_PER_DAY` ограничивает только `open`. Ссылка и версия политики
  для онбординга: `ZIZ_PRIVACY_URL`, `ZIZ_PRIVACY_VERSION`.
