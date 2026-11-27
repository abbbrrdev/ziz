# Пакет / раздел: store-scheduler-httpapi-config

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`.
  `ZIZ_BIRTHDAYS=on` включает отдельный `data/people.json`; напоминания используют существующий
  `ZIZ_PROACTIVE_MAX_DAY`, а не свой лимит.
- `ZIZ_ACCESS=allowlist|invite|open` (по умолчанию `allowlist`) задаёт приём новых личных
  пользователей; `ZIZ_NEW_USERS_PER_DAY` ограничивает только `open`. Ссылка и версия политики
  для онбординга: `ZIZ_PRIVACY_URL`, `ZIZ_PRIVACY_VERSION`.
- `ZIZ_HEALTH_ADDR` (по умолчанию `127.0.0.1:8792`) и `ZIZ_TUNNEL_ADDR` (по умолчанию `127.0.0.1:8791`) ограничены численным loopback IP. При загрузке config проверяет пересечения TCP-слушателей и указывает обе переменные при конфликте; IPv6 wildcard считается dual-stack.
