# Пакет / раздел: calendar

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/calendar` — календарь Ziz: интерфейс `Provider` (List/FreeBusy/Get/
  Create/Update/Delete) с двумя реализациями за `calendar.Service.Provider(handle)`
  (решает сам, какую отдать):
  - Google Calendar (`GoogleClient`, REST v3 на calendars/primary) — доступен,
    когда у handle уже есть скоуп `google.ScopeCalendarEvents` (тот же OAuth-клиент,
    что почта в задаче 1, инкрементальный скоуп — свой ZIZ_GOOGLE_CLIENT_ID не нужен);
  - встроенный календарь Ziz (`Store`, data/calendar.json, атомарная запись) — всегда
    доступен, даже без Google. У каждого handle свой секретный ICS-токен
    (`Store.Token`); подписка `ZIZ_PUBLIC_URL/cal/<token>.ics` отдаётся `app.handleICSFeed`
    через `internal/web`, рендерит `calendar.BuildICS` (RFC 5545: VTIMEZONE на реальном
    смещении `loc` — у Asia/Almaty нет перехода на лето с объединения часовых зон
    Казахстана в 2024-м, поэтому один STANDARD-блок без RRULE; VALARM за `LeaveLead`
    (30 мин) до начала; экранирование и перенос строк по 75 октетов, не разрывая UTF-8).
  Заготовка под IMAP (mail.Provider-подобный интерфейс) не делалась — Provider уже
  достаточно абстрактен для будущего третьего источника.
  Инструменты агента (internal/agent/calendar.go): `connect_calendar` (отдаёт обе
  ссылки — `ics_url` всегда, `google_connect_url` если Google настроен на сервере),
  `calendar_list`, `calendar_free_slots` (окна дня без учёта пробок), `calendar_add_event`
  (при пересечении с другим событием НЕ создаёт, возвращает `conflict` — модель должна
  переспросить человека и повторить с `force:true`), `calendar_update_event`,
  `calendar_delete_event` (ТОЛЬКО после подтверждения — как `email_send_draft`).
  `Agent.ScheduleEvent` — общая точка для автодобавления: создаёт событие в активном
  провайдере и, если есть адрес, напоминание «пора выезжать» за `calendar.LeaveLead`
  тем же механизмом, что `set_reminder` (отдельного планировщика не потребовалось).
  Вызывается из `close_business_chat` (internal/agent/business.go, поля `starts_at`/
  `address`/`duration_minutes`/`people` — структурированный итог брони) и из
  `app.scheduleCallEvent` после звонка (`voice.Result.StartsAt/Address/People`,
  заполняет голосовая модель через расширенный `finish_call`). `agent.Agent.Briefing`
  добавляет события дня той же логикой, что почта. `GoogleClient.ListBirthdays` читает только
  `eventTypes=birthday`; `Service.ImportBirthdays` вызывается однократно и только после согласия
  через функцию дней рождения (`docs/architecture/people.md`).
