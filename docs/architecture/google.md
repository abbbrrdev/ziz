# Пакет / раздел: google

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/google` — OAuth 2.0 (authorization code + PKCE) на чистом net/http для
  одного человека за раз: `Connect(handle, scopes)` → ссылка на вход Google (её
  модель отдаёт человеку как есть), `Callback` обменивает код на токен,
  `Token(ctx, handle)` отдаёт живой access-токен (сам обновляет по refresh-токену).
  Скоупы запрашиваются инкрементально (`include_granted_scopes=true`) — задача 2
  (календарь) добавит свои без потери доступа к почте. Токены — в
  `data/google.json`, зашифрованы `internal/crypt`. `prompt=consent` запрашивается при каждом подключении: нужен новый refresh-токен именно этого аккаунта для корректного отзыва. Если Google его не выдаёт, старый grant не подменяется.
- Задача 26 добавила `google.ScopeTasks` (Google Tasks) и `google.ScopeClassroomCourses`/
  `google.ScopeClassroomCourseWorkMe` (Classroom, только чтение) — тем же клиентом,
  инкрементально, см. `docs/architecture/gtasks.md`/`classroom.md`. `Service.Callback`
  возвращает вторым значением список скоупов, которые запрашивал именно этот
  `Connect` (а не весь накопленный грант) — `app.handleGoogleCallback` по нему решает,
  какое из писем/календаря/задач/Classroom только что подключилось, и шлёт
  соответствующее подтверждение в чат (один общий `/oauth/google/callback` на все
  четыре продукта).

- OAuth callback показывает общее сообщение об ошибке и не выводит ответ провайдера в HTML.

- Старт OAuth одноразовый, TTL 10 минут; callback привязан к cookie отдельной попытки. Уведомление владельцу и отзыв grant описаны в `topics/connectors-oauth.md`.
