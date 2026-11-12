# После задачи 1 (почта)
- [x] Закоммитить (98899a1, запушено).
- [x] Исправить баг (нашёл Claude Code, подтверждено): в `server/internal/agent/business.go`
      у `business_reply` структура `struct{ ChatID, Message string }` без json-тега — `chat_id`
      из ответа модели никогда не попадал в ChatID (Go не сопоставляет snake_case). Работало
      только потому, что resolve берёт единственный открытый тред. Фикс: `ChatID string
      \`json:"chat_id"\`` + тест с двумя открытыми тредами (0e2987c, запушено). `close_business_chat`
      был исправлен раньше, в ходе задачи 2.
- [x] Публичный адрес (Tailscale Funnel) — работает: `https://botest.tail40d67e.ts.net/healthz`
      отвечает 200 снаружи.
- [x] Google Cloud / `.env` на сервере — `ZIZ_PUBLIC_URL`, `ZIZ_GOOGLE_CLIENT_ID`,
      `ZIZ_GOOGLE_CLIENT_SECRET`, `ZIZ_SECRET_KEY`, `ZIZ_MAIL_TEST_TO` все заданы и непустые
      (имена проверены 2026-11-09, значения не смотрел); `/oauth/google/callback` отвечает 400
      (не 404) — маршрут и клиент приняты сервером. Саму консоль Google Cloud (включён ли Gmail
      API, кто в тестовых юзерах) не проверял — сделать самому.
- [x] Деплой: `make server && make deploy` прогнаны 2026-11-09, `systemctl status ziz` active,
      `curl .../healthz` → 200 и локально, и снаружи через Tailscale.
- [ ] Проверить в Telegram: «подключи почту» → вход Google → «что важного в почте?» →
      «ответь на последнее письмо …» → черновик → «да» (в тестовом режиме уйдёт на ZIZ_MAIL_TEST_TO).
- [ ] Помнить: в режиме Testing refresh-токен Google живёт ~7 дней — иногда «подключи почту» заново.
      Для чужих пользователей нужна проверка Google + CASA (restricted scopes) — перед запуском.
