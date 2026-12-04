# Пакет / раздел: twogis

- `internal/twogis` — 2GIS Catalog API (catalog.api.2gis.com/3.0/items, ключ ZIZ_2GIS_KEY, необязателен):
  адрес, рейтинг, часы на сегодня, телефоны, WhatsApp.
- Денег на платный ключ нет: только бесплатный демо-ключ и только как последний источник.
  Весь трафик идёт через `twogis.Metered` (`metered.go`):
  - кэш ответов 7 дней в `data/twogis-cache.json` (AES-256-GCM, контекст `twogis-cache`;
    без ZIZ_SECRET_KEY — только в памяти); «часы на сегодня» из кэша другого дня сбрасываются;
  - счётчик запросов за календарный месяц (переживает перезапуск) — `twogis_requests_month`
    в `/healthz/details`; запрос считается до вызова, даже если 2GIS ответил ошибкой;
  - лимит ZIZ_2GIS_MONTHLY_LIMIT (по умолчанию 1000): дальше `ErrLimit`, Ziz работает без 2GIS;
    при 80% — одно предупреждение в лог за месяц;
  - ключ не логируется (ошибки проходят через `redact.Secret`).
- Где используется (`internal/app/places_health.go`): `places.Fallback{OSM, 2GIS}` — поиск мест
  (find_places, встречи) спрашивает 2GIS, только если OSM упал или ничего не нашёл; в order-flow —
  адрес точки сети, если ни геокодирование OSM, ни сайт сети его не дали (см. `order-flow.md`).
- Парсить сайт 2gis.kz нельзя (правила 2GIS) — только API.
- Тесты: `twogis_test.go`, `metered_test.go` (httptest-фейк: кэш, счётчик, лимит, шифрование),
  `internal/agent/order_branch_address_test.go`.
