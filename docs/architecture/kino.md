# Пакет / раздел: kino

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/kino` — внутренний tRPC kino.kz: sessions.findMovies,
  sessions.getSessions; город — cookie `city` = id города kino.kz;
  buy_url = /ru/movie/{id}/tickets/{session_id}?cinemaId=&cityId=.
  `cities.go` — все 77 городов kino.kz (id, координаты), FindCity (по
  названию/склонению), NearestCity (по геолокации).
  `categories.go` + events.findEvents/events.getSessions — всё остальное,
  что продаёт kino.kz (концерты, театр, стендап, спорт, туры, детям,
  искусство, развлечения). См. «Афиша (не кино)» ниже.

## Бронь места (`ZIZ_KINO_BOOKING=on`)

`booking.go` — авторизованная часть kino.kz: карта зала/цены, резерв места,
создание заказа, отмена. Клик по любому сеансу анонимно всегда редиректит на
`/ru/login`, и ни телефон, ни email на этом сайте не защищены паролем —
только ALTCHA-капча + одноразовый код. Поэтому хранить тут нечего: человек
один раз логинится сам вживую (см. ниже), а дальше запросы идут через уже
залогиненную страницу.

- `internal/browser/session_fetch.go`: `Session.FetchJSON` выполняет
  `fetch(...)` прямо внутри открытой страницы (`Runtime.evaluate` с
  `awaitPromise:true`) — куки сессии kino.kz прикладываются сами, без
  вычисления их в Go. `Session.FindStoredJWT` ищет в `localStorage`/
  `sessionStorage` строку вида `eyJ...` (JWT для `api.kino.kz`) — это
  эвристика по форме токена, не по конкретному ключу хранения; если на
  реальной странице токен хранится иначе, донастроить матчер.
- Эндпоинты: `GET api.kino.kz/new-mediator/seances/hall-plan-prices` (нужен
  `Authorization: Bearer <JWT>`) — места (`hall_plan.places[]`: id, row,
  place, x, y, place_type_id, status) и цены по типам билета
  (`discounts[]`); `POST kino.kz/api/trpc/mediator.reserveSeance` — резерв
  (cookie-сессия, без Bearer), держит место ~5 минут; `POST
  kino.kz/api/trpc/kinoTickets.createInvoice` — создание заказа, отдаёт
  `invoice.id` для ссылки на оплату
  `/ru/movie/{id}/tickets/{session_id}/checkout/{invoice_id}`; `POST
  kino.kz/api/trpc/kinoTickets.deleteInvoice` — досрочная отмена. Связка
  места с ценой — по `zone_id`/`place_type_id` (`HallPlan.DiscountsFor`,
  задокументирована неоднозначность — подтверждено только на одном
  одно-зонном зале).
- `internal/app/kinobooking.go`: свой Chrome-профиль на владельца (ключ
  `"kino:"+owner`, отдельно от `web_task`, чтобы не делить один
  user-data-dir с `browser.Manager`), без логина — переиспользует
  существующий живой-вид web_task (`browser_web.go`/`cloudbrowser.go`):
  `liveView.Resolve` — замыкание, не сырой указатель на сессию, одинаково
  подходит и для `browser.Manager`, и для этого отдельного кэша сессий.
  Простой idle-таймер закрывает Chrome, если владелец не пользовался ~20 минут.
- Инструменты агента (`internal/agent/kino_booking.go`): `movie_seats`,
  `movie_reserve_seat`, `movie_cancel_reservation` — намеренно НЕ с префиксом
  `kino_` (тот префикс уже разрешён в группах и исключён из защиты
  `externalAutomationTool` для чисто информационных kino_*-инструментов; эти
  три — платёжно-смежные и личные). Требует те же предпосылки живого вида,
  что `web_task` (`OPENAI_API_KEY`, `ZIZ_PUBLIC_URL`, `ZIZ_SECRET_KEY`).
